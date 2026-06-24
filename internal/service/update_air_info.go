// Package service holds the application core: orchestration logic that depends
// only on ports (interfaces) it declares, never on concrete adapters.
package service

import (
	"context"
	"sync"
)

// The data sources refreshed for a position. These names are the contract
// between this service and any ingestClient adapter.
const (
	SourceAirQuality    = "air_quality"
	SourceWeather       = "weather"
	SourceEnvironmental = "environmental"
)

// updateSources is the fixed fan-out set, in a stable order.
var updateSources = []string{SourceAirQuality, SourceWeather, SourceEnvironmental}

// IngestOutcome is the transport-agnostic result of one downstream ingest. The
// adapter maps HTTP details onto these fields so the core stays HTTP-free.
type IngestOutcome struct {
	OK           bool  // the source was fetched and persisted
	Unauthorized bool  // the caller's token was rejected
	Err          error // any other failure
}

// ingestClient is the port: triggers a single downstream ingest for one source,
// forwarding the caller's Authorization header.
type ingestClient interface {
	Ingest(ctx context.Context, source, authHeader string, lat, lng float64) IngestOutcome
}

// SourceResult is the per-source outcome reported back to the caller.
type SourceResult struct {
	Status string `json:"status"`          // "ok" | "error"
	Error  string `json:"error,omitempty"` // populated when Status == "error"
}

// UpdateResult aggregates the fan-out. The unexported counters let the HTTP
// adapter pick a status code without re-deriving it from the map.
type UpdateResult struct {
	Results map[string]SourceResult `json:"results"`

	succeeded       int
	allUnauthorized bool
}

// Total reports how many sources were attempted.
func (r UpdateResult) Total() int { return len(r.Results) }

// Succeeded reports how many sources were refreshed successfully.
func (r UpdateResult) Succeeded() int { return r.succeeded }

// AllSucceeded is true when every source was refreshed.
func (r UpdateResult) AllSucceeded() bool { return r.succeeded == len(r.Results) }

// NoneSucceeded is true when no source was refreshed.
func (r UpdateResult) NoneSucceeded() bool { return r.succeeded == 0 }

// Unauthorized is true when every source failed because the token was rejected,
// i.e. the whole request should be treated as unauthorized.
func (r UpdateResult) Unauthorized() bool { return r.allUnauthorized }

// UpdateAirInfoService refreshes all air-data sources for a GPS position by
// fanning out to the downstream ingest endpoints in parallel.
type UpdateAirInfoService struct {
	client ingestClient
}

// NewUpdateAirInfoService builds an UpdateAirInfoService.
func NewUpdateAirInfoService(client ingestClient) *UpdateAirInfoService {
	return &UpdateAirInfoService{client: client}
}

// Update triggers all source ingests concurrently for (lat, lng), forwarding
// authHeader to each, and returns the aggregated outcome. One failing source
// never blocks the others; the partial result is always reported.
func (s *UpdateAirInfoService) Update(ctx context.Context, authHeader string, lat, lng float64) UpdateResult {
	outcomes := make([]IngestOutcome, len(updateSources))

	var wg sync.WaitGroup
	for i, src := range updateSources {
		wg.Add(1)
		go func(i int, src string) {
			defer wg.Done()
			outcomes[i] = s.client.Ingest(ctx, src, authHeader, lat, lng)
		}(i, src)
	}
	wg.Wait()

	res := UpdateResult{Results: make(map[string]SourceResult, len(updateSources))}
	unauthorizedFailures := 0
	for i, src := range updateSources {
		o := outcomes[i]
		switch {
		case o.OK:
			res.succeeded++
			res.Results[src] = SourceResult{Status: "ok"}
		case o.Unauthorized:
			unauthorizedFailures++
			res.Results[src] = SourceResult{Status: "error", Error: "unauthorized"}
		default:
			res.Results[src] = SourceResult{Status: "error", Error: o.Err.Error()}
		}
	}
	// Only call the whole request unauthorized when every failure was a 401 and
	// nothing succeeded — otherwise a single bad source shouldn't mask real data.
	res.allUnauthorized = res.succeeded == 0 && unauthorizedFailures == len(updateSources)

	return res
	
}
