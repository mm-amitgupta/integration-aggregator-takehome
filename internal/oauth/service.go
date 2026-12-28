package oauth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"time"
)

const stateLifetime = 10 * time.Minute

var (
	ErrInvalidConnection = errors.New("provider and user must be valid")
	ErrMissingCallback   = errors.New("code and state are required")
	ErrInvalidState      = errors.New("state is invalid, expired, or already used")
	ErrStateGeneration   = errors.New("could not create OAuth state")
	validProviderName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
)

type plugin interface {
	AuthorizationURL(context.Context, string, string, string) (string, error)
	ExchangeCode(context.Context, string, string, string, string) error
}

type Service struct {
	plugin      plugin
	redirectURL string
	mu          sync.Mutex
	connections map[string]connection
}

func NewService(plugin plugin, redirectURL string) *Service {
	return &Service{
		plugin:      plugin,
		redirectURL: redirectURL,
		connections: make(map[string]connection),
	}
}

func (s *Service) Connect(ctx context.Context, providerName, user string) (ConnectResponse, error) {
	if err := validateConnection(providerName, user); err != nil {
		return ConnectResponse{}, err
	}

	state, err := newState()
	if err != nil {
		return ConnectResponse{}, fmt.Errorf("%w: %v", ErrStateGeneration, err)
	}
	s.put(state, connection{
		provider:  providerName,
		user:      user,
		expiresAt: time.Now().Add(stateLifetime),
	})

	authURL, err := s.plugin.AuthorizationURL(ctx, providerName, state, s.redirectURL)
	if err != nil {
		s.delete(state)
		return ConnectResponse{}, err
	}
	return ConnectResponse{AuthURL: authURL, State: state}, nil
}

func (s *Service) Complete(ctx context.Context, code, state string) error {
	if err := ValidateCallback(code, state); err != nil {
		return err
	}
	connection, ok := s.take(state, time.Now())
	if !ok {
		return ErrInvalidState
	}
	credentialName := connection.provider + "_" + connection.user
	return s.plugin.ExchangeCode(ctx, credentialName, connection.provider, code, s.redirectURL)
}

func (s *Service) put(state string, value connection) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, existing := range s.connections {
		if !time.Now().Before(existing.expiresAt) {
			delete(s.connections, key)
		}
	}
	s.connections[state] = value
}

func (s *Service) delete(state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.connections, state)
}

func (s *Service) take(state string, now time.Time) (connection, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	value, ok := s.connections[state]
	if !ok {
		return connection{}, false
	}
	delete(s.connections, state)
	if !now.Before(value.expiresAt) {
		return connection{}, false
	}
	return value, true
}

func newState() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}
