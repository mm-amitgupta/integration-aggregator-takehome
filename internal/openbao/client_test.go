package openbao

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/arushi-sh/integration-aggregator-takehome/internal/provider"
)

func TestRegisterProviderSendsConfigurationToOpenBao(t *testing.T) {
	const secret = "test-client-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("method = %q, want PUT", r.Method)
		}
		if r.URL.Path != "/v1/oauth2/servers/github" {
			t.Errorf("path = %q, want /v1/oauth2/servers/github", r.URL.Path)
		}
		if got := r.Header.Get("X-Vault-Token"); got != "test-token" {
			t.Errorf("X-Vault-Token = %q, want test-token", got)
		}
		var body struct {
			Provider     string `json:"provider"`
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if body.Provider != "github" || body.ClientID != "test-client-id" || body.ClientSecret != secret {
			t.Errorf("unexpected request body: provider=%q client_id=%q client_secret present=%t", body.Provider, body.ClientID, body.ClientSecret != "")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := NewClient(server.URL, "test-token", server.Client())
	err := client.RegisterProvider(context.Background(), provider.Registration{
		Name:         "github",
		ClientID:     "test-client-id",
		ClientSecret: secret,
	})
	if err != nil {
		t.Fatalf("RegisterProvider() error = %v", err)
	}
}

func TestRegisterProviderDoesNotReturnOpenBaoResponseBody(t *testing.T) {
	const secret = "sensitive-test-value"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(secret))
	}))
	defer server.Close()

	client := NewClient(server.URL, "test-token", server.Client())
	err := client.RegisterProvider(context.Background(), provider.Registration{
		Name: "github", ClientID: "id", ClientSecret: "secret",
	})
	if err == nil {
		t.Fatal("RegisterProvider() error = nil, want an error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatal("OpenBao response body must not be included in errors")
	}
}

func TestRegisterProviderRequiresToken(t *testing.T) {
	client := NewClient("http://openbao.invalid", "", nil)
	err := client.RegisterProvider(context.Background(), provider.Registration{Name: "github"})
	if err == nil || !strings.Contains(err.Error(), "authentication token is not configured") {
		t.Fatalf("RegisterProvider() error = %v, want missing token error", err)
	}
}

func TestRegisterOIDCProviderSendsProviderOptions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/v1/oauth2/servers/local-oidc" {
			t.Errorf("request = %s %s, want PUT /v1/oauth2/servers/local-oidc", r.Method, r.URL.Path)
		}
		var body struct {
			Provider        string            `json:"provider"`
			ProviderOptions map[string]string `json:"provider_options"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		if body.Provider != "oidc" || body.ProviderOptions["issuer_url"] != "http://mock-oauth2-server/default" {
			t.Errorf("unexpected OIDC provider configuration: %#v", body)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := NewClient(server.URL, "test-token", server.Client())
	err := client.RegisterProvider(context.Background(), provider.Registration{
		Name: "local-oidc", Provider: "oidc",
		ProviderOptions: map[string]string{"issuer_url": "http://mock-oauth2-server/default"},
		ClientID:        "client", ClientSecret: "secret",
	})
	if err != nil {
		t.Fatalf("RegisterProvider() error = %v", err)
	}
}

func TestAuthorizationURLUsesPluginEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/v1/oauth2/auth-code-url" {
			t.Errorf("request = %s %s, want PUT /v1/oauth2/auth-code-url", r.Method, r.URL.Path)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		if body["server"] != "github" || body["state"] != "random-state" || body["redirect_url"] != "http://localhost:8080/callback" {
			t.Errorf("unexpected authorization URL request: %#v", body)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"url": "https://github.example/authorize?state=random-state"}})
	}))
	defer server.Close()

	client := NewClient(server.URL, "test-token", server.Client())
	got, err := client.AuthorizationURL(context.Background(), "github", "random-state", "http://localhost:8080/callback")
	if err != nil {
		t.Fatalf("AuthorizationURL() error = %v", err)
	}
	if !strings.Contains(got, "random-state") {
		t.Fatalf("AuthorizationURL() = %q, want state in URL", got)
	}
}

func TestExchangeCodeUsesPluginCredentialsEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/v1/oauth2/creds/github_alice" {
			t.Errorf("request = %s %s, want PUT /v1/oauth2/creds/github_alice", r.Method, r.URL.Path)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		if body["server"] != "github" || body["grant_type"] != "authorization_code" || body["code"] != "temporary-code" || body["redirect_url"] != "http://localhost:8080/callback" {
			t.Errorf("unexpected token exchange request: %#v", body)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client := NewClient(server.URL, "test-token", server.Client())
	if err := client.ExchangeCode(context.Background(), "github_alice", "github", "temporary-code", "http://localhost:8080/callback"); err != nil {
		t.Fatalf("ExchangeCode() error = %v", err)
	}
}

func TestOAuthAPIErrorDoesNotLeakResponseBody(t *testing.T) {
	const sensitive = "response-body-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(sensitive))
	}))
	defer server.Close()

	client := NewClient(server.URL, "test-token", server.Client())
	_, err := client.AuthorizationURL(context.Background(), "github", "state", "http://localhost:8080/callback")
	if err == nil || strings.Contains(err.Error(), sensitive) {
		t.Fatalf("AuthorizationURL() error = %v; want sanitized OpenBao error", err)
	}
}

func TestReadTokenUsesCredentialReadEndpoint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/oauth2/creds/github_alice" {
			t.Errorf("request = %s %s, want GET /v1/oauth2/creds/github_alice", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("X-Vault-Token"); got != "test-token" {
			t.Errorf("X-Vault-Token = %q, want test-token", got)
		}
		_, _ = w.Write([]byte(`{"request_id":"ignored-by-client","data":{"access_token":"test-token-value","type":"Bearer"}}`))
	}))
	defer server.Close()

	client := NewClient(server.URL, "test-token", server.Client())
	data, err := client.ReadToken(context.Background(), "github_alice")
	if err != nil {
		t.Fatalf("ReadToken() error = %v", err)
	}
	if !strings.Contains(string(data), `"access_token":"test-token-value"`) {
		t.Fatalf("ReadToken() data = %s, want access token data", data)
	}
}

func TestReadTokenSanitizesOpenBaoErrors(t *testing.T) {
	const sensitive = "upstream-error-with-secret"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(sensitive))
	}))
	defer server.Close()

	client := NewClient(server.URL, "test-token", server.Client())
	_, err := client.ReadToken(context.Background(), "github_alice")
	if err == nil || strings.Contains(err.Error(), sensitive) {
		t.Fatalf("ReadToken() error = %v; want sanitized error", err)
	}
}
