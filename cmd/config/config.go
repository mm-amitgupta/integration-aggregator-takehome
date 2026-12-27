package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	Port            string
	OpenBaoAddr     string
	OpenBaoToken    string
	OpenBaoMount    string
	RedirectURL     string
	WorkerCount     int
	QueueSize       int
	ShutdownTimeout time.Duration
	LogLevel        string
}

func Load() (Config, error) {
	cfg := Config{
		Port:            envOrDefault("PORT", "8080"),
		OpenBaoAddr:     envOrDefault("OPENBAO_ADDR", "http://127.0.0.1:8200"),
		OpenBaoToken:    os.Getenv("OPENBAO_TOKEN"),
		OpenBaoMount:    envOrDefault("OPENBAO_OAUTH_MOUNT", "oauthapp"),
		RedirectURL:     envOrDefault("OAUTH_REDIRECT_URL", "http://localhost:8080/callback"),
		WorkerCount:     envIntOrDefault("WORKER_COUNT", 4),
		QueueSize:       envIntOrDefault("QUEUE_SIZE", 128),
		ShutdownTimeout: 10 * time.Second,
		LogLevel:        envOrDefault("LOG_LEVEL", "info"),
	}

	if cfg.OpenBaoToken == "" {
		return Config{}, fmt.Errorf("OPENBAO_TOKEN is required")
	}
	return cfg, nil
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envIntOrDefault(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}
