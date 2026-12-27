package worker

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/PuttaManoj/integration-aggregator/internal/store"

	"go.uber.org/zap"
)

type stubReader struct {
	token string
	err   error
	delay time.Duration
}

func (s stubReader) ReadToken(ctx context.Context, provider, userID string) (string, error) {
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return s.token, s.err
}

func TestPoolCompletesJob(t *testing.T) {
	log := zap.NewNop()
	st := store.NewStorage()
	req, err := st.CreateRequest("github", "al	ice")
	if err != nil {
		t.Fatalf("CreateRequest failed: %v", err)
	}

	pool, err := NewPool(log, 2, 8, 2*time.Second, stubReader{token: "gho_test_token"}, st)
	if err != nil {
		t.Fatalf("NewPool failed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool.StartWorkers(ctx, 2)

	if err := pool.Enqueue(Job{RequestID: req.ID, Provider: "github", UserID: "alice"}); err != nil {
		t.Fatalf("Enqueue failed: %v", err)
	}

	pool.Stop()

	got, err := st.GetRequest(req.ID)
	if err != nil {
		t.Fatalf("GetRequest failed: %v", err)
	}
	if got.Status != store.StatusDone || got.Token != "gho_test_token" {
		t.Fatalf("unexpected request state: %+v", got)
	}
}

func TestPoolMarksFailedOnError(t *testing.T) {
	st := store.NewStorage()
	log := zap.NewNop()
	req, err := st.CreateRequest("github", "alice")
	if err != nil {
		t.Fatalf("CreateRequest failed: %v", err)
	}

	pool, err := NewPool(log, 1, 4, 2*time.Second, stubReader{err: errors.New("bao down")}, st)
	if err != nil {
		t.Fatalf("NewPool failed: %v", err)
	}

	pool.StartWorkers(context.Background(), 1)
	if err := pool.Enqueue(Job{RequestID: req.ID, Provider: "github", UserID: "alice"}); err != nil {
		t.Fatalf("Enqueue failed: %v", err)
	}
	pool.Stop()

	got, err := st.GetRequest(req.ID)
	if err != nil {
		t.Fatalf("GetRequest failed: %v", err)
	}
	if got.Status != store.StatusFailed {
		t.Fatalf("expected failed status, got %s", got.Status)
	}
}

func TestPoolBackpressureWhenQueueFull(t *testing.T) {
	st := store.NewStorage()
	log := zap.NewNop()
	pool, err := NewPool(log, 1, 1, 2*time.Second, stubReader{token: "tok"}, st)
	if err != nil {
		t.Fatalf("NewPool failed: %v", err)
	}

	if err := pool.Enqueue(Job{RequestID: "r1", Provider: "github", UserID: "u1"}); err != nil {
		t.Fatalf("first Enqueue failed: %v", err)
	}
	if err := pool.Enqueue(Job{RequestID: "r2", Provider: "github", UserID: "u2"}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("expected ErrQueueFull, got %v", err)
	}

	pool.StartWorkers(context.Background(), 1)
	pool.Stop()
}
