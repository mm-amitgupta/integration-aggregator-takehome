package oauth

import "time"

type ConnectResponse struct {
	AuthURL string `json:"auth_url"`
	State   string `json:"state"`
}

type CallbackResponse struct {
	Status string `json:"status"`
}

type connection struct {
	provider  string
	user      string
	expiresAt time.Time
}
