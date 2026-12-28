package provider

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

type Process struct {
	service *Service
}

func (p *Process) register(c *gin.Context) {
	request, err := decodeRegisterRequest(c)
	if err != nil {
		var inputErr *InputError
		if errors.As(err, &inputErr) {
			c.JSON(inputErr.Status, gin.H{"error": inputErr.Message})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON request body"})
		return
	}

	if err := p.service.Register(c.Request.Context(), request); err != nil {
		var validationErr *ValidationError
		if errors.As(err, &validationErr) {
			c.JSON(http.StatusBadRequest, gin.H{"error": validationErr.Message})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": "could not configure provider in OpenBao"})
		return
	}
	c.JSON(http.StatusCreated, RegisterResponse{Name: request.Name})
}
