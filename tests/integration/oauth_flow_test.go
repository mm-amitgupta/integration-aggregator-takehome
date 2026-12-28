package integration_test

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestIntegrationOAuthFlow(t *testing.T) {
	serviceURL := strings.TrimRight(os.Getenv("INTEGRATION_BASE_URL"), "/")
	issuerURL := os.Getenv("MOCK_OIDC_ISSUER_URL")
	mockBaseURL := strings.TrimRight(os.Getenv("MOCK_OIDC_BASE_URL"), "/")
	if serviceURL == "" || issuerURL == "" || mockBaseURL == "" {
		t.Skip("run with make integration-test to exercise the live service and OpenBao")
	}

	clientID, err := randomHex(16)
	if err != nil {
		t.Fatal("generate test credentials")
	}
	clientSecret, err := randomHex(32)
	if err != nil {
		t.Fatal("generate test credentials")
	}
	providerName := "integration-test"
	userName := "test-user"
	client := &http.Client{Timeout: 15 * time.Second}

	registration := map[string]any{
		"name":     providerName,
		"provider": "oidc",
		"provider_options": map[string]string{
			"issuer_url": issuerURL,
		},
		"client_id":     "e2e-client-" + clientID,
		"client_secret": clientSecret,
	}
	if status := postJSON(t, client, serviceURL+"/providers", registration); status != http.StatusCreated {
		t.Fatalf("provider registration returned HTTP %d, want %d", status, http.StatusCreated)
	}

	connectURL := fmt.Sprintf("%s/providers/%s/users/%s/connect", serviceURL, url.PathEscape(providerName), url.PathEscape(userName))
	connectResponse := postEmpty(t, client, connectURL)
	var connect struct {
		AuthURL string `json:"auth_url"`
		State   string `json:"state"`
	}
	if err := json.Unmarshal(connectResponse, &connect); err != nil {
		t.Fatal("decode connect response")
	}
	if connect.AuthURL == "" || connect.State == "" {
		t.Fatal("connect response omitted authorization URL or state")
	}

	authorizeURL, err := url.Parse(connect.AuthURL)
	if err != nil {
		t.Fatal("parse authorization URL")
	}
	mockBase, err := url.Parse(mockBaseURL)
	if err != nil {
		t.Fatal("parse mock server URL")
	}
	issuer, err := url.Parse(issuerURL)
	if err != nil {
		t.Fatal("parse OIDC issuer URL")
	}
	// The plugin returns the in-cluster service URL. The test reaches that same
	// mock through kubectl port-forward while preserving its in-cluster Host.
	authorizeURL.Host = mockBase.Host
	authorizeRequest, err := http.NewRequest(http.MethodGet, authorizeURL.String(), nil)
	if err != nil {
		t.Fatal("create authorization request")
	}
	authorizeRequest.Host = issuer.Host
	noRedirectClient := &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	authorizeResponse, err := noRedirectClient.Do(authorizeRequest)
	if err != nil {
		t.Fatal("request mock authorization endpoint")
	}
	location := authorizeResponse.Header.Get("Location")
	_ = authorizeResponse.Body.Close()
	if authorizeResponse.StatusCode != http.StatusFound || location == "" {
		t.Fatalf("mock authorization endpoint returned HTTP %d, want redirect", authorizeResponse.StatusCode)
	}
	callbackURL, err := url.Parse(location)
	if err != nil {
		t.Fatal("parse mock callback redirect")
	}
	code := callbackURL.Query().Get("code")
	callbackState := callbackURL.Query().Get("state")
	if code == "" || callbackState != connect.State {
		t.Fatal("mock callback did not return a code with the expected state")
	}

	callbackEndpoint := serviceURL + "/callback?code=" + url.QueryEscape(code) + "&state=" + url.QueryEscape(callbackState)
	callbackResponse := getResponse(t, client, callbackEndpoint)
	if callbackResponse.StatusCode != http.StatusOK {
		_ = callbackResponse.Body.Close()
		t.Fatalf("OAuth callback returned HTTP %d, want %d", callbackResponse.StatusCode, http.StatusOK)
	}
	_ = callbackResponse.Body.Close()

	tokenResponse := getResponse(t, client, fmt.Sprintf("%s/%s/%s", serviceURL, url.PathEscape(providerName), url.PathEscape(userName)))
	if tokenResponse.StatusCode != http.StatusAccepted {
		_ = tokenResponse.Body.Close()
		t.Fatalf("token request returned HTTP %d, want %d", tokenResponse.StatusCode, http.StatusAccepted)
	}
	var queued struct {
		RequestID string `json:"request_id"`
	}
	decodeJSON(t, tokenResponse, &queued)
	if queued.RequestID == "" {
		t.Fatal("token request omitted request ID")
	}

	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		pollResponse := getResponse(t, client, serviceURL+"/requests/"+url.PathEscape(queued.RequestID))
		if pollResponse.StatusCode != http.StatusOK && pollResponse.StatusCode != http.StatusAccepted {
			_ = pollResponse.Body.Close()
			t.Fatalf("request poll returned HTTP %d", pollResponse.StatusCode)
		}
		var poll struct {
			Status string          `json:"status"`
			Result json.RawMessage `json:"result"`
		}
		decodeJSON(t, pollResponse, &poll)
		switch poll.Status {
		case "pending":
			time.Sleep(100 * time.Millisecond)
		case "completed":
			var token struct {
				AccessToken string `json:"access_token"`
			}
			if err := json.Unmarshal(poll.Result, &token); err != nil {
				t.Fatal("decode completed token response")
			}
			if token.AccessToken == "" {
				t.Fatal("OpenBao completed without an access token")
			}
			return
		case "failed":
			t.Fatal("OpenBao plugin reported token retrieval failure")
		default:
			t.Fatalf("unexpected request status %q", poll.Status)
		}
	}
	t.Fatal("timed out waiting for the OpenBao token result")
}

func postJSON(t *testing.T, client *http.Client, endpoint string, body any) int {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal("encode request")
	}
	request, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		t.Fatal("create request")
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal("send request to service")
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	return response.StatusCode
}

func getJSON(t *testing.T, client *http.Client, endpoint string) []byte {
	t.Helper()
	response := getResponse(t, client, endpoint)
	if response.StatusCode != http.StatusOK {
		_ = response.Body.Close()
		t.Fatalf("request returned HTTP %d, want %d", response.StatusCode, http.StatusOK)
	}
	return readBody(t, response)
}

func postEmpty(t *testing.T, client *http.Client, endpoint string) []byte {
	t.Helper()
	request, err := http.NewRequest(http.MethodPost, endpoint, nil)
	if err != nil {
		t.Fatal("create request")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal("send request to service")
	}
	if response.StatusCode != http.StatusOK {
		_ = response.Body.Close()
		t.Fatalf("request returned HTTP %d, want %d", response.StatusCode, http.StatusOK)
	}
	return readBody(t, response)
}

func getResponse(t *testing.T, client *http.Client, endpoint string) *http.Response {
	t.Helper()
	response, err := client.Get(endpoint)
	if err != nil {
		t.Fatal("send request to service")
	}
	return response
}

func decodeJSON(t *testing.T, response *http.Response, target any) {
	t.Helper()
	body := readBody(t, response)
	if err := json.Unmarshal(body, target); err != nil {
		t.Fatal("decode service response")
	}
}

func readBody(t *testing.T, response *http.Response) []byte {
	t.Helper()
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal("read service response")
	}
	return body
}

func randomHex(size int) (string, error) {
	value := make([]byte, size)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return hex.EncodeToString(value), nil
}
