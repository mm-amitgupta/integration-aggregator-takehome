package provider

import "context"

type providerWriter interface {
	RegisterProvider(context.Context, Registration) error
}

// Service validates provider registrations and delegates secret storage to
// the injected OpenBao client.
type Service struct {
	writer providerWriter
}

func NewService(writer providerWriter) *Service {
	return &Service{writer: writer}
}

func (s *Service) Register(ctx context.Context, request *RegisterRequest) error {
	if err := ValidateRegistration(request); err != nil {
		return err
	}
	return s.writer.RegisterProvider(ctx, Registration{
		Name:            request.Name,
		Provider:        request.Provider,
		ProviderOptions: request.ProviderOptions,
		ClientID:        request.ClientID,
		ClientSecret:    request.ClientSecret,
	})
}
