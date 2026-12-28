package provider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type fakeWriter struct {
	registration Registration
	err          error
	calls        int
}

func (f *fakeWriter) RegisterProvider(_ context.Context, registration Registration) error {
	f.registration = registration
	f.calls++
	return f.err
}

func TestRegisterProviderSuccess(t *testing.T) {
	writer := &fakeWriter{}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/providers", strings.NewReader(
		`{"name":"github","client_id":"id-123","client_secret":"secret-456"}`,
	))
	router := gin.New()
	RegisterRoutes(router, NewService(writer))
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusCreated || !strings.Contains(recorder.Body.String(), `"name":"github"`) {
		t.Fatalf("response = %d %s", recorder.Code, recorder.Body.String())
	}
	if writer.calls != 1 || writer.registration.Provider != "github" || writer.registration.ClientSecret != "secret-456" {
		t.Fatalf("registration = %#v, calls = %d", writer.registration, writer.calls)
	}
	if strings.Contains(recorder.Body.String(), "secret-456") {
		t.Fatal("provider response leaked client secret")
	}
}

func TestRegisterProviderOIDCOptions(t *testing.T) {
	writer := &fakeWriter{}
	request := httptest.NewRequest(http.MethodPost, "/providers", strings.NewReader(
		`{"name":"local-dex","provider":"oidc","provider_options":{"issuer_url":"http://dex.test/default"},"client_id":"client","client_secret":"secret"}`,
	))
	recorder := httptest.NewRecorder()
	router := gin.New()
	RegisterRoutes(router, NewService(writer))
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusCreated || writer.registration.ProviderOptions["issuer_url"] != "http://dex.test/default" {
		t.Fatalf("response=%d registration=%#v", recorder.Code, writer.registration)
	}
}

func TestRegisterProviderRejectsInvalidBodies(t *testing.T) {
	cases := []struct{ name, body string }{
		{"malformed JSON", `{"name":`},
		{"missing fields", `{"client_id":"id","client_secret":"secret"}`},
		{"unknown field", `{"name":"github","client_id":"id","client_secret":"secret","extra":true}`},
		{"multiple values", `{"name":"github","client_id":"id","client_secret":"secret"} {}`},
		{"bad provider name", `{"name":"bad/name","client_id":"id","client_secret":"secret"}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			writer := &fakeWriter{}
			recorder := httptest.NewRecorder()
			router := gin.New()
			RegisterRoutes(router, NewService(writer))
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/providers", strings.NewReader(testCase.body)))
			if recorder.Code != http.StatusBadRequest || writer.calls != 0 {
				t.Fatalf("response=%d %s calls=%d", recorder.Code, recorder.Body.String(), writer.calls)
			}
		})
	}
}

func TestRegisterProviderOpenBaoFailureIsSanitized(t *testing.T) {
	writer := &fakeWriter{err: errors.New("private backend detail")}
	recorder := httptest.NewRecorder()
	router := gin.New()
	RegisterRoutes(router, NewService(writer))
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/providers", strings.NewReader(
		`{"name":"github","client_id":"id","client_secret":"secret"}`,
	)))
	if recorder.Code != http.StatusBadGateway || strings.Contains(recorder.Body.String(), "private backend detail") {
		t.Fatalf("response = %d %q", recorder.Code, recorder.Body.String())
	}
}
