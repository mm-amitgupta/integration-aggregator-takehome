package provider

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
)

var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

type ValidationError struct {
	Message string
}

type InputError struct {
	Status  int
	Message string
}

func (e *InputError) Error() string { return e.Message }

const maxRequestBytes = 1 << 20

func decodeRegisterRequest(c *gin.Context) (*RegisterRequest, error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBytes)
	defer c.Request.Body.Close()

	var request RegisterRequest
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			return nil, &InputError{Status: http.StatusRequestEntityTooLarge, Message: "request body is too large"}
		}
		return nil, &InputError{Status: http.StatusBadRequest, Message: "invalid JSON request body"}
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, &InputError{Status: http.StatusBadRequest, Message: "request body must contain one JSON object"}
	}
	return &request, nil
}

func (e *ValidationError) Error() string { return e.Message }

// ValidateRegistration checks the provider registration fields and fills the
// provider type from the name when callers omit it.
func ValidateRegistration(request *RegisterRequest) error {
	request.Name = strings.TrimSpace(request.Name)
	request.Provider = strings.TrimSpace(request.Provider)
	if request.Name == "" || strings.TrimSpace(request.ClientID) == "" || strings.TrimSpace(request.ClientSecret) == "" {
		return &ValidationError{Message: "name, client_id, and client_secret are required"}
	}
	if !validName.MatchString(request.Name) {
		return &ValidationError{Message: "name must contain only letters, numbers, underscores, and hyphens"}
	}
	if request.Provider == "" {
		request.Provider = request.Name
	}
	if !validName.MatchString(request.Provider) {
		return &ValidationError{Message: "provider must contain only letters, numbers, underscores, and hyphens"}
	}
	return nil
}
