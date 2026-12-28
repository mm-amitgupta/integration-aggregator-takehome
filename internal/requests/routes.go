package requests

import "github.com/gin-gonic/gin"

// RegisterRoutes attaches asynchronous token request endpoints.
func RegisterRoutes(router gin.IRoutes, service *Service) {
	process := &Process{service: service}
	router.GET("/requests/:id", process.poll)
	router.GET("/:provider/:user", process.retrieve)
}
