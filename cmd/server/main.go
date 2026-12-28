package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/arushi-sh/integration-aggregator-takehome/internal/config"
	"github.com/arushi-sh/integration-aggregator-takehome/internal/oauth"
	"github.com/arushi-sh/integration-aggregator-takehome/internal/openbao"
	"github.com/arushi-sh/integration-aggregator-takehome/internal/provider"
	"github.com/arushi-sh/integration-aggregator-takehome/internal/requests"
	"github.com/gin-gonic/gin"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg := config.Load()
	baoClient := openbao.NewClient(cfg.OpenBaoAddr, cfg.OpenBaoToken, nil)
	router := newRouter(baoClient, cfg)

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serverErr := make(chan error, 1)
	go func() { serverErr <- server.ListenAndServe() }()
	log.Printf("HTTP server listening on %s", cfg.HTTPAddr)

	select {
	case err := <-serverErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
			return fmt.Errorf("shut down HTTP server: %w", err)
		}
		if err := <-serverErr; !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("HTTP server stopped unexpectedly: %w", err)
		}
		return nil
	}
}

func newRouter(baoClient *openbao.Client, cfg config.Config) *gin.Engine {
	router := gin.New()
	router.RedirectTrailingSlash = false
	router.RedirectFixedPath = false
	router.HandleMethodNotAllowed = true
	router.Use(gin.RecoveryWithWriter(io.Discard))
	router.GET("/health", func(c *gin.Context) {
		c.Header("Content-Type", "application/json")
		c.Data(http.StatusOK, "application/json", []byte("{\"status\":\"ok\"}\n"))
	})
	provider.RegisterRoutes(router, provider.NewService(baoClient))
	oauth.RegisterRoutes(router, oauth.NewService(baoClient, cfg.OAuthRedirectURL))
	requests.RegisterRoutes(router, requests.NewService(baoClient))
	return router
}
