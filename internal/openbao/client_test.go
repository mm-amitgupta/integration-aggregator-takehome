package openbao

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
)

func TestReadTokenRetriesTransient503ThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if n < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"access_token":"tok-123"}}`))
	}))
	defer srv.Close()

	log := zap.NewNop()

	client, err := NewClient(log, Config{
		BaseURL:     srv.URL,
		Token:       "dev-token",
		Mount:       "oauthapp",
		MaxRetries:  3,
		BaseBackoff: 10 * time.Millisecond,
		MaxBackoff:  50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	tok, err := client.ReadToken(context.Background(), "github", "alice")
	if err != nil {
		t.Fatalf("ReadToken failed: %v", err)
	}
	if tok != "tok-123" {
		t.Fatalf("expected tok-123, got %s", tok)
	}
	if calls.Load() != 3 {
		t.Fatalf("expected 3 attempts, got %d", calls.Load())
	}
}

func TestReadTokenDoesNotRetry404(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	log := zap.NewNop()
	client, err := NewClient(log, Config{
		BaseURL:     srv.URL,
		Token:       "dev-token",
		MaxRetries:  3,
		BaseBackoff: 10 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewClient failed: %v", err)
	}

	_, err = client.ReadToken(context.Background(), "github", "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 attempt without retry, got %d", calls.Load())
	}
}
