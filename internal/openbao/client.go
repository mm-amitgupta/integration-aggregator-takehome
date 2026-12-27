package openbao

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"
)

var ErrNotFound = errors.New("openbao resource not found")

type Config struct {
	BaseURL     string
	Token       string
	Mount       string
	Timeout     time.Duration
	MaxRetries  int
	BaseBackoff time.Duration
	MaxBackoff  time.Duration
	HTTPClient  *http.Client
}

type Client struct {
	log        *zap.Logger
	cfg        Config
	httpClient *http.Client
	rng        *rand.Rand
}

type ProviderConfig struct {
	ClientID        string            `json:"client_id"`
	ClientSecret    string            `json:"client_secret"`
	Provider        string            `json:"provider"`
	ProviderOptions map[string]string `json:"provider_options,omitempty"`
}

func NewClient(log *zap.Logger, cfg Config) (*Client, error) {
	if cfg.BaseURL == "" {
		return nil, fmt.Errorf("openbao base URL is required")
	}
	if cfg.Token == "" {
		return nil, fmt.Errorf("openbao token is required")
	}
	if cfg.Mount == "" {
		cfg.Mount = "oauthapp"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.MaxRetries < 0 {
		cfg.MaxRetries = 0
	}
	if cfg.BaseBackoff <= 0 {
		cfg.BaseBackoff = 100 * time.Millisecond
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = 2 * time.Second
	}

	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: cfg.Timeout}
	}

	return &Client{
		log:        log,
		cfg:        cfg,
		httpClient: hc,
		rng:        rand.New(rand.NewSource(time.Now().UnixNano())),
	}, nil
}

// RegisterProvider writes OAuth client credentials to the oauthapp plugin config.
func (c *Client) RegisterProvider(ctx context.Context, name string, provider ProviderConfig) error {
	path := fmt.Sprintf("/v1/%s/servers/%s", strings.Trim(c.cfg.Mount, "/"), name)

	payload := map[string]any{
		"client_id":     provider.ClientID,
		"client_secret": provider.ClientSecret,
		"provider":      provider.Provider,
	}

	if len(provider.ProviderOptions) > 0 {
		payload["provider_options"] = provider.ProviderOptions
	}

	_, err := c.doWithRetry(ctx, http.MethodPut, path, payload)
	return err
}

// AuthCodeURL asks the oauthapp plugin to construct the provider authorization URL.
func (c *Client) AuthCodeURL(ctx context.Context, provider, userID, redirectURL, state string) (string, error) {
	path := fmt.Sprintf("/v1/%s/auth-code-url", strings.Trim(c.cfg.Mount, "/"))

	payload := map[string]any{
		"server":       provider,
		"redirect_url": redirectURL,
		"state":        state,
	}

	body, err := c.doWithRetry(ctx, http.MethodPut, path, payload)
	if err != nil {
		return "", err
	}

	var resp struct {
		Data struct {
			AuthURL string `json:"auth_url"`
			URL     string `json:"url"`
		} `json:"data"`
	}

	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("decode auth-code-url response: %w", err)
	}

	if resp.Data.AuthURL != "" {
		return resp.Data.AuthURL, nil
	}

	if resp.Data.URL != "" {
		return resp.Data.URL, nil
	}

	return "", fmt.Errorf("openbao response missing authorization URL")
}

// ExchangeCode hands the OAuth callback authorization code to the plugin.
func (c *Client) ExchangeCode(ctx context.Context, provider, userID, code, state, redirectURL string) error {
	path := fmt.Sprintf("/v1/%s/creds/%s_%s", strings.Trim(c.cfg.Mount, "/"), provider, userID)

	payload := map[string]any{
		"server":       provider,
		"grant_type":   "authorization_code",
		"code":         code,
		"redirect_url": redirectURL,
	}

	_, err := c.doWithRetry(ctx, http.MethodPut, path, payload)
	return err
}

// ReadToken fetches the current (or refreshed) access token for a user from OpenBao.
func (c *Client) ReadToken(ctx context.Context, provider, userID string) (string, error) {
	path := fmt.Sprintf("/v1/%s/creds/%s_%s", strings.Trim(c.cfg.Mount, "/"), provider, userID)
	body, err := c.doWithRetry(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}

	var resp struct {
		Data struct {
			AccessToken string `json:"access_token"`
			Token       string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("decode token response: %w", err)
	}
	if resp.Data.AccessToken != "" {
		return resp.Data.AccessToken, nil
	}
	if resp.Data.Token != "" {
		return resp.Data.Token, nil
	}
	return "", fmt.Errorf("openbao response missing access token")
}

// Ready checks OpenBao health for readiness probes.
func (c *Client) Ready(ctx context.Context) error {
	_, err := c.doWithRetry(ctx, http.MethodGet, "/v1/sys/health", nil)
	return err
}

func (c *Client) doWithRetry(ctx context.Context, method, path string, payload any) ([]byte, error) {
	var rawBody []byte
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("marshal openbao request: %w", err)
		}
		rawBody = b
	}

	url := strings.TrimRight(c.cfg.BaseURL, "/") + path
	var lastErr error

	for attempt := 0; attempt <= c.cfg.MaxRetries; attempt++ {
		if attempt > 0 {
			delay := c.backoffDuration(attempt)
			timer := time.NewTimer(delay)
			c.log.Warn("do with retry, openbao_retry",
				zap.String("method", method),
				zap.String("path", path),
				zap.Int("attempt", attempt),
				zap.Int64("backoff_ms", delay.Milliseconds()),
			)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
		}

		var bodyReader io.Reader
		if rawBody != nil {
			bodyReader = bytes.NewReader(rawBody)
		}

		req, err := http.NewRequestWithContext(ctx, method, url, bodyReader)
		if err != nil {
			return nil, fmt.Errorf("build openbao request: %w", err)
		}
		req.Header.Set("X-Vault-Token", c.cfg.Token)
		if rawBody != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("openbao %s %s: %w", method, path, err)
			continue
		}

		respBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = fmt.Errorf("read openbao response: %w", readErr)
			continue
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return respBytes, nil
		}

		if resp.StatusCode == http.StatusNotFound {
			return nil, ErrNotFound
		}

		// Do not retry 4xx errors (except 429 rate limits).
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			c.log.Error("openbao_request_failed",
				zap.String("method", method),
				zap.String("path", path),
				zap.Int("attempts", attempt+1),
			)
			return nil, fmt.Errorf("openbao %s %s failed with status %d", method, path, resp.StatusCode)
		}

		lastErr = fmt.Errorf("openbao %s %s transient status %d", method, path, resp.StatusCode)
	}

	return nil, lastErr
}

func (c *Client) backoffDuration(attempt int) time.Duration {
	delay := c.cfg.BaseBackoff << (attempt - 1)
	if delay > c.cfg.MaxBackoff {
		delay = c.cfg.MaxBackoff
	}
	jitter := time.Duration(c.rng.Int63n(int64(delay/4) + 1))
	return delay + jitter
}
