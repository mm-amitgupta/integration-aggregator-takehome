package oauth

import "github.com/gin-gonic/gin"

// RegisterRoutes attaches OAuth endpoints to the shared Gin router.
func RegisterRoutes(router gin.IRoutes, service *Service) {
	process := &Process{service: service}
	router.POST("/providers/:provider/users/:user/connect", process.connect)
	router.GET("/callback", process.callback)
}
