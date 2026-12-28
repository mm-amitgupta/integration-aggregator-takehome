package oauth

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

type Process struct {
	service *Service
}

func (p *Process) connect(c *gin.Context) {
	response, err := p.service.Connect(c.Request.Context(), c.Param("provider"), c.Param("user"))
	if errors.Is(err, ErrInvalidConnection) {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if errors.Is(err, ErrStateGeneration) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create OAuth state"})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "could not get authorization URL from OpenBao"})
		return
	}
	c.JSON(http.StatusOK, response)
}

func (p *Process) callback(c *gin.Context) {
	code, state := c.Query("code"), c.Query("state")
	if err := ValidateCallback(code, state); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := p.service.Complete(c.Request.Context(), code, state); err != nil {
		if errors.Is(err, ErrInvalidState) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "state is invalid, expired, or already used"})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": "OpenBao could not complete the OAuth connection"})
		return
	}
	c.JSON(http.StatusOK, CallbackResponse{Status: "connected"})
}
