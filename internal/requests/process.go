package requests

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

type Process struct {
	service *Service
}

func (p *Process) retrieve(c *gin.Context) {
	providerName, user := c.Param("provider"), c.Param("user")
	if err := ValidateTokenRequest(providerName, user); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	id, err := p.service.Start(providerName, user)
	if err != nil {
		if errors.Is(err, ErrPendingLimit) {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "token request capacity reached"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create token request"})
		return
	}
	location := "/requests/" + id
	c.Header("Location", location)
	c.JSON(http.StatusAccepted, gin.H{"request_id": id, "status": StatusPending})
}

func (p *Process) poll(c *gin.Context) {
	response, ok := p.service.Poll(c.Param("id"))
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "request not found"})
		return
	}
	switch response.Status {
	case StatusPending:
		c.JSON(http.StatusAccepted, gin.H{"request_id": response.RequestID, "status": response.Status})
	case StatusCompleted:
		c.JSON(http.StatusOK, response)
	case StatusFailed:
		c.JSON(http.StatusOK, gin.H{"request_id": response.RequestID, "status": response.Status, "error": "token retrieval failed"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "request has an invalid status"})
	}
}
