package router

import (
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"

	_ "github.com/HARUTDOKHOYAN/aqi_analyze_service/docs"
	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/config"
	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/handler"
	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/middleware"
)

// New builds the Gin engine and registers all application routes.
func New(cfg *config.Config, updateAirInfo *handler.UpdateAirInfoHandler) *gin.Engine {
	r := gin.Default()

	r.GET("/health", handler.Health)

	// Protected API group — every route requires a Bearer token that
	// auth-service confirms via introspection.
	v1 := r.Group("/api/v1")
	v1.Use(middleware.Introspect(cfg))
	{
		v1.POST("/update_air_info", updateAirInfo.UpdateAirInfo)
	}

	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))

	return r
}
