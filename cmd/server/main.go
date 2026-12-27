package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/PuttaManoj/integration-aggregator/cmd/config"
	"github.com/PuttaManoj/integration-aggregator/cmd/logger"
	"github.com/PuttaManoj/integration-aggregator/internal/httpapi"
	"github.com/PuttaManoj/integration-aggregator/internal/openbao"
	"github.com/PuttaManoj/integration-aggregator/internal/store"
	"github.com/PuttaManoj/integration-aggregator/internal/worker"

	"go.uber.org/zap"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic("error loading config: " + err.Error())
	}

	log, err := logger.New(cfg.LogLevel)

	baoClient, err := openbao.NewClient(log, openbao.Config{
		BaseURL:     cfg.OpenBaoAddr,
		Token:       cfg.OpenBaoToken,
		Mount:       cfg.OpenBaoMount,
		Timeout:     10 * time.Second,
		MaxRetries:  3,
		BaseBackoff: 150 * time.Millisecond,
		MaxBackoff:  2 * time.Second,
	})
	if err != nil {
		log.Fatal("openbao client init failed: %v", zap.Error(err))
	}

	st := store.NewStorage()

	pool, err := worker.NewPool(log, cfg.WorkerCount, cfg.QueueSize, 15*time.Second, baoClient, st)
	if err != nil {
		log.Fatal("worker pool init failed: %v", zap.Error(err))
	}

	workerCtx, cancelWorkers := context.WithCancel(context.Background())
	log.Info("worker_pool_started", zap.Int("workers", cfg.WorkerCount), zap.Int("queue_size", cfg.QueueSize))
	pool.Start(workerCtx)

	handler := httpapi.NewHandler(log, baoClient, st, pool, cfg.RedirectURL)
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("server starting", zap.String("port", cfg.Port))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case <-sigCtx.Done():
		log.Info("shutdown_started")
	case err := <-errCh:
		log.Error("server error: %v", zap.Error(err))
	}

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancelShutdown()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("http shutdown error", zap.Error(err))
	}

	pool.Stop()
	cancelWorkers()
	log.Info("shutdown complete")
}
