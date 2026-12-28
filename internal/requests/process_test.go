package requests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type fakeReader struct {
	mu      sync.Mutex
	data    json.RawMessage
	err     error
	calls   int
	started chan struct{}
	release chan struct{}
}

func (f *fakeReader) ReadToken(_ context.Context, _ string) (json.RawMessage, error) {
	f.mu.Lock()
	f.calls++
	data, err, started, release := append(json.RawMessage(nil), f.data...), f.err, f.started, f.release
	f.mu.Unlock()
	if started != nil {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	if release != nil {
		<-release
	}
	return data, err
}

func testRouter(reader *fakeReader) *gin.Engine {
	router := gin.New()
	RegisterRoutes(router, NewService(reader))
	return router
}

func TestTokenRequestReturns202ThenCompletedResult(t *testing.T) {
	reader := &fakeReader{
		data:    json.RawMessage(`{"access_token":"test-access-token","type":"Bearer"}`),
		started: make(chan struct{}, 1),
		release: make(chan struct{}),
	}
	router := testRouter(reader)
	initial := httptest.NewRecorder()
	router.ServeHTTP(initial, httptest.NewRequest(http.MethodGet, "/github/alice", nil))
	if initial.Code != http.StatusAccepted {
		t.Fatalf("initial status=%d", initial.Code)
	}
	var queued struct {
		RequestID string `json:"request_id"`
		Status    string `json:"status"`
	}
	if err := json.NewDecoder(initial.Body).Decode(&queued); err != nil {
		t.Fatal(err)
	}
	if queued.RequestID == "" || queued.Status != StatusPending || initial.Header().Get("Location") != "/requests/"+queued.RequestID {
		t.Fatalf("response=%#v location=%q", queued, initial.Header().Get("Location"))
	}
	<-reader.started

	pending := httptest.NewRecorder()
	router.ServeHTTP(pending, httptest.NewRequest(http.MethodGet, initial.Header().Get("Location"), nil))
	if pending.Code != http.StatusAccepted || !strings.Contains(pending.Body.String(), `"status":"pending"`) {
		t.Fatalf("pending poll=%d %s", pending.Code, pending.Body.String())
	}
	close(reader.release)
	completed := waitFor(t, router, initial.Header().Get("Location"), StatusCompleted)
	if completed.Code != http.StatusOK || !strings.Contains(completed.Body.String(), "test-access-token") {
		t.Fatalf("completed poll=%d %s", completed.Code, completed.Body.String())
	}
	reader.mu.Lock()
	calls := reader.calls
	reader.mu.Unlock()
	if calls != 1 {
		t.Fatalf("token reads=%d, want 1", calls)
	}
}

func TestTokenRequestFailedAndUnknownPolling(t *testing.T) {
	router := testRouter(&fakeReader{err: errors.New("private OpenBao detail")})
	initial := httptest.NewRecorder()
	router.ServeHTTP(initial, httptest.NewRequest(http.MethodGet, "/github/alice", nil))
	var queued struct {
		RequestID string `json:"request_id"`
	}
	if err := json.NewDecoder(initial.Body).Decode(&queued); err != nil {
		t.Fatal(err)
	}
	failed := waitFor(t, router, "/requests/"+queued.RequestID, StatusFailed)
	if failed.Code != http.StatusOK || !strings.Contains(failed.Body.String(), `"error":"token retrieval failed"`) || strings.Contains(failed.Body.String(), "private OpenBao detail") {
		t.Fatalf("failed poll=%d %s", failed.Code, failed.Body.String())
	}
	unknown := httptest.NewRecorder()
	router.ServeHTTP(unknown, httptest.NewRequest(http.MethodGet, "/requests/missing", nil))
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown poll status=%d", unknown.Code)
	}
}

func TestConcurrentRequestsReceiveUniqueIDsAndRunOnce(t *testing.T) {
	const total = 24
	reader := &fakeReader{data: json.RawMessage(`{"access_token":"token"}`), started: make(chan struct{}, total), release: make(chan struct{})}
	router := testRouter(reader)
	ids := make(chan string, total)
	var group sync.WaitGroup
	for range total {
		group.Add(1)
		go func() {
			defer group.Done()
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/github/alice", nil))
			if recorder.Code != http.StatusAccepted {
				t.Errorf("status=%d", recorder.Code)
				return
			}
			var response struct {
				RequestID string `json:"request_id"`
			}
			if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
				t.Errorf("decode response: %v", err)
				return
			}
			ids <- response.RequestID
		}()
	}
	group.Wait()
	close(ids)
	seen := make(map[string]bool, total)
	for id := range ids {
		if id == "" || seen[id] {
			t.Fatalf("empty or duplicate request ID %q", id)
		}
		seen[id] = true
	}
	for range total {
		<-reader.started
	}
	reader.mu.Lock()
	calls := reader.calls
	reader.mu.Unlock()
	if calls != total {
		t.Fatalf("token reads=%d, want %d", calls, total)
	}
	close(reader.release)
}

func TestInvalidProviderAndUserAreRejected(t *testing.T) {
	router := testRouter(&fakeReader{})
	for _, target := range []string{"/bad!/alice", "/github/bad!"} {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
		if recorder.Code != http.StatusBadRequest {
			t.Errorf("GET %s status=%d", target, recorder.Code)
		}
	}
}

func TestCleanupExpiresTerminalButKeepsPending(t *testing.T) {
	service := NewService(&fakeReader{})
	old := time.Now().Add(-terminalRetention - time.Second)
	service.requests["old-completed"] = queuedRequest{ID: "old-completed", Status: StatusCompleted, finishedAt: old}
	service.requests["old-failed"] = queuedRequest{ID: "old-failed", Status: StatusFailed, finishedAt: old}
	service.requests["pending"] = queuedRequest{ID: "pending", Status: StatusPending}
	service.requests["recent"] = queuedRequest{ID: "recent", Status: StatusCompleted, finishedAt: time.Now()}

	if _, ok := service.Poll("old-completed"); ok {
		t.Fatal("expired completed request was retained")
	}
	if _, ok := service.Poll("old-failed"); ok {
		t.Fatal("expired failed request was retained")
	}
	if response, ok := service.Poll("pending"); !ok || response.Status != StatusPending {
		t.Fatalf("pending request was lost: response=%#v exists=%t", response, ok)
	}
	if response, ok := service.Poll("recent"); !ok || response.Status != StatusCompleted {
		t.Fatalf("recent terminal request was lost: response=%#v exists=%t", response, ok)
	}
}

func TestTerminalCapEvictsOldestTerminalOnly(t *testing.T) {
	service := NewService(&fakeReader{})
	now := time.Now()
	service.requests["pending"] = queuedRequest{ID: "pending", Status: StatusPending}
	for i := 0; i <= maxTerminalRequests; i++ {
		id := fmt.Sprintf("terminal-%05d", i)
		service.requests[id] = queuedRequest{ID: id, Status: StatusCompleted, finishedAt: now.Add(time.Duration(i) * time.Nanosecond)}
	}
	service.mu.Lock()
	service.cleanupLocked(now.Add(time.Second))
	size := len(service.requests)
	service.mu.Unlock()
	if size != maxTerminalRequests+1 {
		t.Fatalf("retained records=%d, want %d terminal plus pending", size, maxTerminalRequests+1)
	}
	if _, ok := service.Poll("terminal-00000"); ok {
		t.Fatal("oldest terminal request was retained")
	}
	if response, ok := service.Poll("pending"); !ok || response.Status != StatusPending {
		t.Fatalf("pending request was lost: response=%#v exists=%t", response, ok)
	}
}

func TestPendingLimitRejectsWithoutDroppingRequests(t *testing.T) {
	service := NewService(&fakeReader{})
	for i := 0; i < maxPendingRequests; i++ {
		id := fmt.Sprintf("pending-%04d", i)
		service.requests[id] = queuedRequest{ID: id, Status: StatusPending}
	}
	if _, err := service.Start("github", "alice"); !errors.Is(err, ErrPendingLimit) {
		t.Fatalf("Start error=%v, want pending capacity error", err)
	}
	if count := service.pendingCountLocked(); count != maxPendingRequests {
		t.Fatalf("pending count=%d, want %d", count, maxPendingRequests)
	}
}

func TestPendingLimitReturnsServiceUnavailable(t *testing.T) {
	service := NewService(&fakeReader{})
	for i := 0; i < maxPendingRequests; i++ {
		id := fmt.Sprintf("pending-%04d", i)
		service.requests[id] = queuedRequest{ID: id, Status: StatusPending}
	}
	router := gin.New()
	RegisterRoutes(router, service)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/github/alice", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}

func waitFor(t *testing.T, router http.Handler, path, status string) *httptest.ResponseRecorder {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if strings.Contains(recorder.Body.String(), `"status":"`+status+`"`) {
			return recorder
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("request did not reach status %q", status)
	return nil
}
