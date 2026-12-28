package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type fakePlugin struct {
	mu            sync.Mutex
	state         string
	urlErr        error
	exchangeErr   error
	exchangeCount int
	credential    string
	code          string
}

func (f *fakePlugin) AuthorizationURL(_ context.Context, _, state, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = state
	if f.urlErr != nil {
		return "", f.urlErr
	}
	return "https://provider.example/authorize?state=" + url.QueryEscape(state), nil
}

func (f *fakePlugin) ExchangeCode(_ context.Context, credential, _, code, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.exchangeCount++
	f.credential = credential
	f.code = code
	return f.exchangeErr
}

func TestConnectAndCallbackConsumeStateOnce(t *testing.T) {
	plugin := &fakePlugin{}
	service := NewService(plugin, "http://localhost:8080/callback")
	router := gin.New()
	RegisterRoutes(router, service)

	connect := httptest.NewRecorder()
	router.ServeHTTP(connect, httptest.NewRequest(http.MethodPost, "/providers/github/users/alice/connect", nil))
	if connect.Code != http.StatusOK {
		t.Fatalf("connect status = %d; body=%s", connect.Code, connect.Body.String())
	}
	var result ConnectResponse
	if err := json.NewDecoder(connect.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.State == "" || len(result.State) < 40 || !strings.Contains(result.AuthURL, result.State) {
		t.Fatalf("connect response = %#v", result)
	}

	callback := httptest.NewRecorder()
	router.ServeHTTP(callback, httptest.NewRequest(http.MethodGet, "/callback?code=private-code&state="+url.QueryEscape(result.State), nil))
	if callback.Code != http.StatusOK || strings.Contains(callback.Body.String(), "private-code") {
		t.Fatalf("callback response = %d %q", callback.Code, callback.Body.String())
	}
	replay := httptest.NewRecorder()
	router.ServeHTTP(replay, httptest.NewRequest(http.MethodGet, "/callback?code=again&state="+url.QueryEscape(result.State), nil))
	if replay.Code != http.StatusBadRequest || plugin.exchangeCount != 1 || plugin.credential != "github_alice" {
		t.Fatalf("replay response=%d exchanges=%d credential=%q", replay.Code, plugin.exchangeCount, plugin.credential)
	}
}

func TestCallbackRejectsMissingAndUnknownState(t *testing.T) {
	plugin := &fakePlugin{}
	router := gin.New()
	RegisterRoutes(router, NewService(plugin, "http://localhost:8080/callback"))
	for _, target := range []string{"/callback", "/callback?code=code", "/callback?state=unknown", "/callback?code=code&state=unknown"} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("GET %s status=%d", target, recorder.Code)
		}
	}
}

func TestConnectAndCallbackSanitizePluginErrors(t *testing.T) {
	plugin := &fakePlugin{urlErr: errors.New("private detail")}
	router := gin.New()
	RegisterRoutes(router, NewService(plugin, "http://localhost:8080/callback"))
	connect := httptest.NewRecorder()
	router.ServeHTTP(connect, httptest.NewRequest(http.MethodPost, "/providers/github/users/alice/connect", nil))
	if connect.Code != http.StatusBadGateway || strings.Contains(connect.Body.String(), "private detail") {
		t.Fatalf("connect = %d %q", connect.Code, connect.Body.String())
	}

	plugin.urlErr = nil
	plugin.exchangeErr = errors.New("private detail")
	service := NewService(plugin, "http://localhost:8080/callback")
	connected, err := service.Connect(context.Background(), "github", "alice")
	if err != nil {
		t.Fatal(err)
	}
	router = gin.New()
	RegisterRoutes(router, service)
	callback := httptest.NewRecorder()
	router.ServeHTTP(callback, httptest.NewRequest(http.MethodGet, "/callback?code=secret-code&state="+url.QueryEscape(connected.State), nil))
	if callback.Code != http.StatusBadGateway || strings.Contains(callback.Body.String(), "secret-code") || strings.Contains(callback.Body.String(), "private detail") {
		t.Fatalf("callback = %d %q", callback.Code, callback.Body.String())
	}
}

func TestExpiredStateIsRejected(t *testing.T) {
	service := NewService(&fakePlugin{}, "http://localhost:8080/callback")
	service.put("expired", connection{provider: "github", user: "alice", expiresAt: time.Unix(100, 0)})
	if _, ok := service.take("expired", time.Unix(100, 0)); ok {
		t.Fatal("expired state was accepted")
	}
}
