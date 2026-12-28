package provider

// Registration is the provider configuration written to OpenBao.
type Registration struct {
	Name            string            `json:"name"`
	Provider        string            `json:"provider"`
	ProviderOptions map[string]string `json:"provider_options,omitempty"`
	ClientID        string            `json:"client_id"`
	ClientSecret    string            `json:"client_secret"`
}

// RegisterRequest is the JSON payload accepted by POST /providers.
type RegisterRequest struct {
	Name            string            `json:"name"`
	Provider        string            `json:"provider"`
	ProviderOptions map[string]string `json:"provider_options"`
	ClientID        string            `json:"client_id"`
	ClientSecret    string            `json:"client_secret"`
}

// RegisterResponse confirms the provider name without echoing credentials.
type RegisterResponse struct {
	Name string `json:"name"`
}
