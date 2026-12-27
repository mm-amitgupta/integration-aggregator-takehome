package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

var (
	ErrProviderNotFound = errors.New("provider not found")
	ErrStateNotFound    = errors.New("oauth state not found or already used")
	ErrRequestNotFound  = errors.New("request not found")
)

type OAuthState struct {
	Provider  string
	UserID    string
	CreatedAt time.Time
}

type RequestStatus string

const (
	StatusPending RequestStatus = "pending"
	StatusDone    RequestStatus = "done"
	StatusFailed  RequestStatus = "failed"
)

type AsyncRequest struct {
	ID        string        `json:"id"`
	Provider  string        `json:"provider"`
	UserID    string        `json:"user_id"`
	Status    RequestStatus `json:"status"`
	Token     string        `json:"access_token,omitempty"`
	Error     string        `json:"error,omitempty"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

type Storage struct {
	mu        sync.RWMutex
	providers map[string]struct{}
	states    map[string]OAuthState
	requests  map[string]AsyncRequest
}

func NewStorage() *Storage {
	return &Storage{
		providers: make(map[string]struct{}),
		states:    make(map[string]OAuthState),
		requests:  make(map[string]AsyncRequest),
	}
}

func (s *Storage) AddProvider(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.providers[name] = struct{}{}
}

func (s *Storage) HasProvider(name string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.providers[name]
	return ok
}

func (s *Storage) CreateState(provider, userID string) (string, error) {
	state, err := randomHex(16)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.states[state] = OAuthState{
		Provider:  provider,
		UserID:    userID,
		CreatedAt: time.Now().UTC(),
	}
	return state, nil
}

// ConsumeState validates and deletes the state atomically to prevent replay.
func (s *Storage) ConsumeState(state string) (OAuthState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.states[state]
	if !ok {
		return OAuthState{}, ErrStateNotFound
	}
	delete(s.states, state)
	return st, nil
}

func (s *Storage) CreateRequest(provider, userID string) (AsyncRequest, error) {
	id, err := randomHex(12)
	if err != nil {
		return AsyncRequest{}, err
	}
	now := time.Now().UTC()
	req := AsyncRequest{
		ID:        id,
		Provider:  provider,
		UserID:    userID,
		Status:    StatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests[id] = req
	return req, nil
}

func (s *Storage) GetRequest(id string) (AsyncRequest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	req, ok := s.requests[id]
	if !ok {
		return AsyncRequest{}, ErrRequestNotFound
	}
	return req, nil
}

func (s *Storage) CompleteRequest(id, token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if req, ok := s.requests[id]; ok {
		req.Status = StatusDone
		req.Token = token
		req.UpdatedAt = time.Now().UTC()
		s.requests[id] = req
	}
}

func (s *Storage) FailRequest(id, errMsg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if req, ok := s.requests[id]; ok {
		req.Status = StatusFailed
		req.Error = errMsg
		req.UpdatedAt = time.Now().UTC()
		s.requests[id] = req
	}
}

func randomHex(bytes int) (string, error) {
	b := make([]byte, bytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
