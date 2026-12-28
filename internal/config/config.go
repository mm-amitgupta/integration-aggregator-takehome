package config

import "os"

const (
	defaultHTTPAddr    = ":8080"
	defaultOpenBaoAddr = "http://127.0.0.1:8200"
	defaultRedirectURL = "http://localhost:8080/callback"
)

// Config contains the service's runtime configuration.
type Config struct {
	HTTPAddr         string
	OpenBaoAddr      string
	OpenBaoToken     string
	OAuthRedirectURL string
}

// Load reads runtime configuration from environment variables.
func Load() Config {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = defaultHTTPAddr
	}

	openBaoAddr := os.Getenv("OPENBAO_ADDR")
	if openBaoAddr == "" {
		openBaoAddr = defaultOpenBaoAddr
	}
	redirectURL := os.Getenv("OAUTH_REDIRECT_URL")
	if redirectURL == "" {
		redirectURL = defaultRedirectURL
	}

	return Config{
		HTTPAddr:         addr,
		OpenBaoAddr:      openBaoAddr,
		OpenBaoToken:     os.Getenv("OPENBAO_TOKEN"),
		OAuthRedirectURL: redirectURL,
	}
}
