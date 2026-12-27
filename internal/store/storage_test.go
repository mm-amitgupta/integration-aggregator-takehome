package store

import "testing"

func TestStateConsumeIsOneTime(t *testing.T) {
	s := NewStorage()
	state, err := s.CreateState("github", "user-1")
	if err != nil {
		t.Fatalf("CreateState failed: %v", err)
	}

	got, err := s.ConsumeState(state)
	if err != nil {
		t.Fatalf("ConsumeState failed: %v", err)
	}
	if got.Provider != "github" || got.UserID != "user-1" {
		t.Fatalf("unexpected state: %+v", got)
	}

	if _, err := s.ConsumeState(state); err != ErrStateNotFound {
		t.Fatalf("expected ErrStateNotFound on replay, got %v", err)
	}
}

func TestRequestLifecycle(t *testing.T) {
	s := NewStorage()
	req, err := s.CreateRequest("github", "user-1")
	if err != nil {
		t.Fatalf("CreateRequest failed: %v", err)
	}
	if req.Status != StatusPending {
		t.Fatalf("expected pending, got %s", req.Status)
	}

	s.CompleteRequest(req.ID, "secret-token")
	got, err := s.GetRequest(req.ID)
	if err != nil {
		t.Fatalf("GetRequest failed: %v", err)
	}
	if got.Status != StatusDone || got.Token != "secret-token" {
		t.Fatalf("unexpected request: %+v", got)
	}
}
