package openbao

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/arushi-sh/integration-aggregator-takehome/internal/provider"
)

const oauthMount = "oauth2"

// Client speaks to the OpenBao HTTP API. OAuth code exchange stays in the plugin.

// Client writes provider configuration to the oauthapp secrets engine.
type Client struct {
	address    string
	token      string
	httpClient *http.Client
}

// NewClient creates a client for OpenBao's HTTP API.
func NewClient(address, token string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}

	return &Client{
		address:    strings.TrimRight(address, "/"),
		token:      token,
		httpClient: httpClient,
	}
}

// RegisterProvider writes the oauthapp server configuration. The plugin stores
// the client secret in OpenBao; this client does not persist it.
func (c *Client) RegisterProvider(ctx context.Context, registration provider.Registration) error {
	if c.token == "" {
		return fmt.Errorf("OpenBao authentication token is not configured")
	}

	providerName := registration.Provider
	if providerName == "" {
		providerName = registration.Name
	}
	body, err := json.Marshal(struct {
		Provider        string            `json:"provider"`
		ProviderOptions map[string]string `json:"provider_options,omitempty"`
		ClientID        string            `json:"client_id"`
		ClientSecret    string            `json:"client_secret"`
	}{
		Provider:        providerName,
		ProviderOptions: registration.ProviderOptions,
		ClientID:        registration.ClientID,
		ClientSecret:    registration.ClientSecret,
	})
	if err != nil {
		return fmt.Errorf("encode OpenBao provider configuration: %w", err)
	}

	endpoint := c.address + "/v1/" + oauthMount + "/servers/" + url.PathEscape(registration.Name)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create OpenBao request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Vault-Token", c.token)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("send provider configuration to OpenBao: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("OpenBao rejected provider configuration with status %d", resp.StatusCode)
	}

	return nil
}

// AuthorizationURL asks oauthapp to construct the provider's authorization URL.
func (c *Client) AuthorizationURL(ctx context.Context, server, state, redirectURL string) (string, error) {
	var response struct {
		Data struct {
			URL string `json:"url"`
		} `json:"data"`
	}
	request := struct {
		Server      string `json:"server"`
		State       string `json:"state"`
		RedirectURL string `json:"redirect_url"`
	}{Server: server, State: state, RedirectURL: redirectURL}
	if err := c.write(ctx, "/auth-code-url", request, &response); err != nil {
		return "", err
	}
	if response.Data.URL == "" {
		return "", fmt.Errorf("OpenBao returned no authorization URL")
	}
	return response.Data.URL, nil
}

// ExchangeCode asks oauthapp to exchange and persist the authorization code.
func (c *Client) ExchangeCode(ctx context.Context, credentialName, server, code, redirectURL string) error {
	request := struct {
		Server      string `json:"server"`
		GrantType   string `json:"grant_type"`
		Code        string `json:"code"`
		RedirectURL string `json:"redirect_url"`
	}{Server: server, GrantType: "authorization_code", Code: code, RedirectURL: redirectURL}
	return c.write(ctx, "/creds/"+url.PathEscape(credentialName), request, nil)
}

// ReadToken reads a credential from oauthapp. The plugin owns token freshness
// and refresh behavior; this method only returns the plugin's response data.
func (c *Client) ReadToken(ctx context.Context, credentialName string) (json.RawMessage, error) {
	if c.token == "" {
		return nil, fmt.Errorf("OpenBao authentication token is not configured")
	}
	endpoint := c.address + "/v1/" + oauthMount + "/creds/" + url.PathEscape(credentialName)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create OpenBao token request: %w", err)
	}
	req.Header.Set("X-Vault-Token", c.token)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send token request to OpenBao: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("OpenBao rejected token request with status %d", resp.StatusCode)
	}
	var response struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&response); err != nil {
		return nil, fmt.Errorf("decode OpenBao token response")
	}
	if len(response.Data) == 0 || string(response.Data) == "null" {
		return nil, fmt.Errorf("OpenBao returned no token data")
	}
	return response.Data, nil
}

func (c *Client) write(ctx context.Context, path string, body any, result any) error {
	if c.token == "" {
		return fmt.Errorf("OpenBao authentication token is not configured")
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode OpenBao request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.address+"/v1/"+oauthMount+path, bytes.NewReader(encoded))
	if err != nil {
		return fmt.Errorf("create OpenBao request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Vault-Token", c.token)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("send request to OpenBao: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("OpenBao rejected OAuth request with status %d", resp.StatusCode)
	}
	if result != nil {
		if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
			return fmt.Errorf("decode OpenBao response")
		}
	}
	return nil
}
