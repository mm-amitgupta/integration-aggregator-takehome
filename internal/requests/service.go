package requests

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

const (
	terminalRetention   = 15 * time.Minute
	maxPendingRequests  = 1000
	maxTerminalRequests = 10000
)

var ErrPendingLimit = errors.New("too many pending token requests")

type tokenReader interface {
	ReadToken(context.Context, string) (json.RawMessage, error)
}

// Service owns asynchronous token requests and their in-memory results.
type Service struct {
	mu       sync.RWMutex
	requests map[string]queuedRequest
	reader   tokenReader
}

func NewService(reader tokenReader) *Service {
	return &Service{requests: make(map[string]queuedRequest), reader: reader}
}

func (s *Service) Start(providerName, user string) (string, error) {
	var id string
	for {
		var err error
		id, err = newID()
		if err != nil {
			return "", fmt.Errorf("generate request ID: %w", err)
		}
		s.mu.Lock()
		s.cleanupLocked(time.Now())
		if s.pendingCountLocked() >= maxPendingRequests {
			s.mu.Unlock()
			return "", ErrPendingLimit
		}
		if _, exists := s.requests[id]; !exists {
			s.requests[id] = queuedRequest{ID: id, Status: StatusPending}
			s.mu.Unlock()
			break
		}
		s.mu.Unlock()
	}

	go func() {
		result, err := s.reader.ReadToken(context.Background(), providerName+"_"+user)
		s.mu.Lock()
		defer s.mu.Unlock()
		record := s.requests[id]
		if record.Status != StatusPending {
			return
		}
		if err != nil {
			record.Status = StatusFailed
			record.Err = err
		} else {
			record.Status = StatusCompleted
			record.Result = append(json.RawMessage(nil), result...)
		}
		record.finishedAt = time.Now()
		s.requests[id] = record
		s.cleanupLocked(record.finishedAt)
	}()

	return id, nil
}

func (s *Service) Poll(id string) (PollResponse, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cleanupLocked(time.Now())
	record, ok := s.requests[id]
	if !ok {
		return PollResponse{}, false
	}
	response := PollResponse{RequestID: record.ID, Status: record.Status}
	if record.Status == StatusCompleted {
		response.Result = append(json.RawMessage(nil), record.Result...)
	}
	return response, true
}

// cleanupLocked expires terminal records and caps their count. Pending records
// are never removed; Start applies backpressure instead when pending is full.
// The caller must hold s.mu.
func (s *Service) cleanupLocked(now time.Time) {
	terminal := make([]queuedRequest, 0)
	for id, record := range s.requests {
		if record.Status == StatusPending {
			continue
		}
		if !record.finishedAt.IsZero() && now.Sub(record.finishedAt) >= terminalRetention {
			delete(s.requests, id)
			continue
		}
		terminal = append(terminal, record)
	}
	if len(terminal) <= maxTerminalRequests {
		return
	}
	sort.Slice(terminal, func(i, j int) bool {
		return terminal[i].finishedAt.Before(terminal[j].finishedAt)
	})
	for _, record := range terminal[:len(terminal)-maxTerminalRequests] {
		delete(s.requests, record.ID)
	}
}

func (s *Service) pendingCountLocked() int {
	count := 0
	for _, record := range s.requests {
		if record.Status == StatusPending {
			count++
		}
	}
	return count
}

func newID() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}
