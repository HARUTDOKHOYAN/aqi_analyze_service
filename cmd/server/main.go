package main

import (
	"log"

	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/config"
	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/external/ingest"
	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/handler"
	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/router"
	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/service"
)

// @title           AQI Analyze Service API
// @version         1.0
// @description     Service that analyzes Air Quality Index data.
// @BasePath        /
//
// @securityDefinitions.apikey  BearerAuth
// @in                          header
// @name                        Authorization
// @description                 Type "Bearer" followed by a space and your JWT, e.g. "Bearer eyJ...".
func main() {
	cfg := config.Load()

	// Driven adapter -> core service -> driving adapter.
	ingestClient := ingest.New(cfg.IngestBaseURL, cfg.IngestTimeout)
	updateAirInfoSvc := service.NewUpdateAirInfoService(ingestClient)
	updateAirInfoHandler := handler.NewUpdateAirInfoHandler(updateAirInfoSvc)

	r := router.New(cfg, updateAirInfoHandler)

	log.Printf("starting server in %s mode on port %s", cfg.Env, cfg.Port)
	if err := r.Run(":" + cfg.Port); err != nil {
		log.Fatalf("failed to start server: %v", err)
	}
}
