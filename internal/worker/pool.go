package worker

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/PuttaManoj/integration-aggregator/internal/store"

	"go.uber.org/zap"
)

var ErrQueueFull = errors.New("async worker queue is full")

type TokenReader interface {
	ReadToken(ctx context.Context, provider, userID string) (string, error)
}

type Job struct {
	RequestID string
	Provider  string
	UserID    string
}

type Pool struct {
	log        *zap.Logger
	reader     TokenReader
	store      *store.Storage
	jobs       chan Job
	workers    int
	jobTimeout time.Duration
	wg         sync.WaitGroup
	stopOnce   sync.Once
	closed     chan struct{}
}

func NewPool(log *zap.Logger, workerCount, queueSize int, jobTimeout time.Duration, reader TokenReader, st *store.Storage) (*Pool, error) {
	if workerCount <= 0 {
		return nil, fmt.Errorf("workerCount must be > 0")
	}
	if queueSize <= 0 {
		return nil, fmt.Errorf("queueSize must be > 0")
	}
	if jobTimeout <= 0 {
		jobTimeout = 15 * time.Second
	}
	if reader == nil {
		return nil, fmt.Errorf("reader is required")
	}
	if st == nil {
		return nil, fmt.Errorf("store is required")
	}

	return &Pool{
		log:        log,
		reader:     reader,
		store:      st,
		jobs:       make(chan Job, queueSize),
		workers:    workerCount,
		jobTimeout: jobTimeout,
		closed:     make(chan struct{}),
	}, nil
}

func (p *Pool) Start(ctx context.Context) {
	for i := 0; i < p.workers; i++ {
		p.wg.Add(1)
		go p.runWorker(ctx)
	}
}

// StartWorkers launches n worker goroutines that process jobs until Stop is called.
func (p *Pool) StartWorkers(ctx context.Context, workerCount int) {
	if workerCount <= 0 {
		workerCount = 1
	}
	for i := 0; i < workerCount; i++ {
		p.wg.Add(1)
		go p.runWorker(ctx)
	}
}

// Enqueue submits a job without blocking indefinitely. Returns ErrQueueFull under backpressure.
func (p *Pool) Enqueue(job Job) error {
	select {
	case <-p.closed:
		return errors.New("worker pool is shutting down")
	default:
	}

	select {
	case p.jobs <- job:
		return nil
	default:
		return ErrQueueFull
	}
}

// Stop closes the job channel and waits for in-flight workers to finish.
func (p *Pool) Stop() {
	p.stopOnce.Do(func() {
		close(p.closed)
		close(p.jobs)
		p.wg.Wait()
	})
}

func (p *Pool) runWorker(ctx context.Context) {
	defer p.wg.Done()

	for job := range p.jobs {
		start := time.Now()
		jobCtx, cancel := context.WithTimeout(ctx, p.jobTimeout)
		token, err := p.reader.ReadToken(jobCtx, job.Provider, job.UserID)
		cancel()
		elapsedMs := time.Since(start).Milliseconds()

		if err != nil {
			p.log.Warn("async_token_failed",
				zap.String("request_id", job.RequestID),
				zap.String("provider", job.Provider),
				zap.String("user", job.UserID),
				zap.Int64("duration_ms", elapsedMs),
			)
			p.store.FailRequest(job.RequestID, "failed to retrieve token from openbao")
			continue
		}

		p.log.Info("async_token_completed",
			zap.String("request_id", job.RequestID),
			zap.String("provider", job.Provider),
			zap.String("user", job.UserID),
			zap.Int64("duration_ms", elapsedMs),
		)
		p.store.CompleteRequest(job.RequestID, token)
	}
}
