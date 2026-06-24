package config

import (
	"log"
	"os"
	"time"
)

// Config holds the application configuration loaded from the environment.
type Config struct {
	Port string
	Env  string

	// IngestBaseURL is the base URL of google_AQI_api_service, whose
	// /api/v1/ingest/* endpoints this service fans out to.
	IngestBaseURL string
	// IngestTimeout bounds each downstream ingest HTTP call.
	IngestTimeout time.Duration

	// AuthIntrospectURL is auth-service's token introspection endpoint, used to
	// validate incoming Bearer tokens.
	AuthIntrospectURL string
	// IntrospectCacheTTL is how long a validated token is trusted from cache.
	IntrospectCacheTTL time.Duration
}

// Load reads configuration from environment variables, applying sensible
// defaults when a variable is not set.
func Load() *Config {
	return &Config{
		Port:          getEnv("PORT", "8083"),
		Env:           getEnv("APP_ENV", "development"),
		IngestBaseURL:      getEnv("AQI_INGEST_BASE_URL", "http://localhost:8082"),
		IngestTimeout:      getDuration("AQI_INGEST_TIMEOUT", 10*time.Second),
		AuthIntrospectURL:  getEnv("AUTH_INTROSPECT_URL", "http://localhost:8081/api/v1/auth/introspect"),
		IntrospectCacheTTL: getDuration("INTROSPECT_CACHE_TTL", 60*time.Second),
	}
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && value != "" {
		return value
	}
	return fallback
}

func getDuration(key string, fallback time.Duration) time.Duration {
	if value, ok := os.LookupEnv(key); ok && value != "" {
		if d, err := time.ParseDuration(value); err == nil {
			return d
		}
		log.Printf("config: invalid %s=%q, using default %s", key, value, fallback)
	}
	return fallback
}
