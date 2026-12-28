package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arushi-sh/integration-aggregator-takehome/internal/config"
	"github.com/arushi-sh/integration-aggregator-takehome/internal/openbao"
)

func TestHealthEndpoint(t *testing.T) {
	cfg := config.Config{OAuthRedirectURL: "http://localhost:8080/callback"}
	router := newRouter(openbao.NewClient("http://127.0.0.1:8200", "", nil), cfg)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health", nil))
	if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "application/json" || recorder.Body.String() != `{"status":"ok"}`+"\n" {
		t.Fatalf("health response = %d %q %q", recorder.Code, recorder.Header().Get("Content-Type"), recorder.Body.String())
	}
}

func TestKnownPathWithUnsupportedMethodReturns405(t *testing.T) {
	cfg := config.Config{OAuthRedirectURL: "http://localhost:8080/callback"}
	router := newRouter(openbao.NewClient("http://127.0.0.1:8200", "", nil), cfg)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/providers", nil))
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusMethodNotAllowed)
	}
}
