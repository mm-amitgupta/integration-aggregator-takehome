package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/PuttaManoj/integration-aggregator/internal/openbao"
	"github.com/PuttaManoj/integration-aggregator/internal/store"
	"github.com/PuttaManoj/integration-aggregator/internal/worker"

	"go.uber.org/zap"
)

type OAuthBroker interface {
	RegisterProvider(ctx context.Context, name string, provider openbao.ProviderConfig) error
	AuthCodeURL(ctx context.Context, provider, userID, redirectURL, state string) (string, error)
	ExchangeCode(ctx context.Context, provider, userID, code, state, redirectURL string) error
	Ready(ctx context.Context) error
}

type JobEnqueuer interface {
	Enqueue(job worker.Job) error
}

type Handler struct {
	log         *zap.Logger
	broker      OAuthBroker
	store       *store.Storage
	queue       JobEnqueuer
	redirectURL string

	idemMu   sync.Mutex
	idemKeys map[string]string // "provider:user:key" -> requestID
}

func NewHandler(log *zap.Logger, broker OAuthBroker, st *store.Storage, queue JobEnqueuer, redirectURL string) *Handler {
	return &Handler{
		log:         log,
		broker:      broker,
		store:       st,
		queue:       queue,
		redirectURL: redirectURL,
		idemKeys:    make(map[string]string),
	}
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.handleHealthz)
	mux.HandleFunc("GET /readyz", h.handleReadyz)
	mux.HandleFunc("POST /providers", h.handleRegisterProvider)
	mux.HandleFunc("POST /providers/{provider}/users/{user}/connect", h.handleConnectUser)
	mux.HandleFunc("GET /callback", h.handleCallback)
	mux.HandleFunc("GET /requests/{id}", h.handleGetRequest)
	mux.HandleFunc("GET /{provider}/{user}", h.handleStartTokenRetrieval)
	return mux
}

func (h *Handler) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	if err := h.broker.Ready(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

type registerProviderRequest struct {
	Name            string            `json:"name"`
	Provider        string            `json:"provider"`
	ClientID        string            `json:"client_id"`
	ClientSecret    string            `json:"client_secret"`
	ProviderOptions map[string]string `json:"provider_options,omitempty"`
}

func (h *Handler) handleRegisterProvider(w http.ResponseWriter, r *http.Request) {
	h.log.Info("handle register provider, started")
	var req registerProviderRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}

	providerType := strings.TrimSpace(req.Provider)

	if strings.TrimSpace(req.Name) == "" ||
		strings.TrimSpace(req.ClientID) == "" ||
		strings.TrimSpace(req.ClientSecret) == "" ||
		providerType == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": "name, provider, client_id, and client_secret are required",
		})
		return
	}

	err := h.broker.RegisterProvider(r.Context(), req.Name, openbao.ProviderConfig{
		ClientID:        req.ClientID,
		ClientSecret:    req.ClientSecret,
		Provider:        providerType,
		ProviderOptions: req.ProviderOptions,
	})

	if err != nil {
		h.log.Error("handle register provider, failed", zap.String("provider", req.Name), zap.String("err", err.Error()))
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "failed to register provider in openbao"})
		return
	}

	h.store.AddProvider(req.Name)
	h.log.Info("handle register provider, succeeded", zap.String("provider", req.Name))
	writeJSON(w, http.StatusCreated, map[string]string{"provider": req.Name, "status": "registered"})
}

func (h *Handler) handleConnectUser(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	userID := r.PathValue("user")
	if !h.store.HasProvider(provider) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "provider not registered"})
		return
	}
	h.log.Info("handle connect user", zap.String("provider", provider), zap.String("user", userID))

	state, err := h.store.CreateState(provider, userID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to generate oauth state"})
		return
	}

	authURL, err := h.broker.AuthCodeURL(r.Context(), provider, userID, h.redirectURL, state)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "failed to build authorization url"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"auth_url": authURL,
		"state":    state,
	})
}

func (h *Handler) handleCallback(w http.ResponseWriter, r *http.Request) {
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	if code == "" || state == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "code and state are required"})
		return
	}

	st, err := h.store.ConsumeState(state)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid or expired state"})
		return
	}

	if err := h.broker.ExchangeCode(r.Context(), st.Provider, st.UserID, code, state, h.redirectURL); err != nil {
		h.log.Error("handle call back, exchange failure", zap.String("provider", st.Provider), zap.String("user", st.UserID))
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "failed to exchange oauth code"})
		return
	}

	h.log.Info("handle call back, success", zap.String("provider", st.Provider), zap.String("user", st.UserID))

	writeJSON(w, http.StatusOK, map[string]string{
		"status":   "connected",
		"provider": st.Provider,
		"user":     st.UserID,
	})
}

func (h *Handler) handleStartTokenRetrieval(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	userID := r.PathValue("user")
	if provider == "" || userID == "" || provider == "callback" || provider == "requests" || provider == "providers" {
		h.log.Warn("handle start token retreival, token_request_invalid_path",
			zap.String("provider", provider),
			zap.String("user", userID),
		)
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	if !h.store.HasProvider(provider) {
		h.log.Warn("handle start token retreival, token_request_unknown_provider",
			zap.String("provider", provider),
			zap.String("user", userID),
		)
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "provider not registered"})
		return
	}

	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idemKey != "" {
		composite := provider + ":" + userID + ":" + idemKey
		h.idemMu.Lock()
		existingID, ok := h.idemKeys[composite]
		h.idemMu.Unlock()
		if ok {
			if existingReq, err := h.store.GetRequest(existingID); err == nil {
				h.log.Info("handle start token retreival, token_request_deduped",
					zap.String("provider", provider),
					zap.String("user", userID),
					zap.String("request_id", existingReq.ID),
					zap.String("status", string(existingReq.Status)),
				)
				w.Header().Set("Location", "/requests/"+existingReq.ID)
				writeJSON(w, http.StatusAccepted, map[string]any{
					"request_id": existingReq.ID,
					"status":     existingReq.Status,
				})
				return
			}
		}
	}

	reqRecord, err := h.store.CreateRequest(provider, userID)
	if err != nil {
		h.log.Error("handle start token retreival, token_request_create_failed",
			zap.String("provider", provider),
			zap.String("user", userID),
			zap.Error(err),
		)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to create request"})
		return
	}

	if err := h.queue.Enqueue(worker.Job{
		RequestID: reqRecord.ID,
		Provider:  provider,
		UserID:    userID,
	}); err != nil {
		status := http.StatusServiceUnavailable
		event := "token_queue_enqueue_failed"
		if errors.Is(err, worker.ErrQueueFull) {
			status = http.StatusTooManyRequests
			event = "token_queue_saturated"
		}
		h.log.Warn("handle start token retrieval, "+event,
			zap.String("provider", provider),
			zap.String("user", userID),
			zap.String("request_id", reqRecord.ID),
			zap.Int("http_status", status),
			zap.Error(err),
		)
		h.store.FailRequest(reqRecord.ID, "queue backpressure")
		writeJSON(w, status, map[string]string{"error": "async worker queue saturated"})
		return
	}

	if idemKey != "" {
		composite := provider + ":" + userID + ":" + idemKey
		h.idemMu.Lock()
		h.idemKeys[composite] = reqRecord.ID
		h.idemMu.Unlock()
	}

	h.log.Info("handle start token retreival, token_request_queued",
		zap.String("provider", provider),
		zap.String("user", userID),
		zap.String("request_id", reqRecord.ID),
	)

	w.Header().Set("Location", "/requests/"+reqRecord.ID)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"request_id": reqRecord.ID,
		"status":     store.StatusPending,
	})
}

func (h *Handler) handleGetRequest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	reqRecord, err := h.store.GetRequest(id)
	if err != nil {
		h.log.Warn("handle get request, request_not_found",
			zap.String("request_id", id),
		)
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "request not found"})
		return
	}
	writeJSON(w, http.StatusOK, reqRecord)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
