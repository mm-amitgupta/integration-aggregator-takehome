package oauth

// ValidateCallback checks the required callback query values before processing.
func ValidateCallback(code, state string) error {
	if code == "" || state == "" {
		return ErrMissingCallback
	}
	return nil
}

func validateConnection(providerName, user string) error {
	if !validProviderName.MatchString(providerName) || user == "" || len(user) > 128 {
		return ErrInvalidConnection
	}
	return nil
}
