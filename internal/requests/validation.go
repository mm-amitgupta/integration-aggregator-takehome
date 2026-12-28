package requests

import (
	"errors"
	"regexp"
)

var (
	validProvider = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	validUser     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@-]{0,127}$`)
)

var ErrInvalidTokenRequest = errors.New("provider and user must be valid")

// ValidateTokenRequest checks route values before a background request is queued.
func ValidateTokenRequest(providerName, user string) error {
	if !validProvider.MatchString(providerName) || !validUser.MatchString(user) {
		return ErrInvalidTokenRequest
	}
	return nil
}
