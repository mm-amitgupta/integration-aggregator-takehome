package provider

import "github.com/gin-gonic/gin"

// RegisterRoutes attaches provider endpoints to the shared Gin router.
func RegisterRoutes(router gin.IRoutes, service *Service) {
	process := &Process{service: service}
	router.POST("/providers", process.register)
}
