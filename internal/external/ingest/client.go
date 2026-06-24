// Package ingest is a driven (outbound) adapter that triggers the
// fetch-then-persist ingest endpoints of google_AQI_api_service over HTTP.
package ingest

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/service"
)

// Downstream paths on google_AQI_api_service, keyed by the domain source name
// the orchestration service uses.
var sourcePaths = map[string]string{
	service.SourceAirQuality:    "/api/v1/ingest/air-quality",
	service.SourceWeather:       "/api/v1/ingest/weather",
	service.SourceEnvironmental: "/api/v1/ingest/environmental",
}

// Client calls google_AQI_api_service's ingest endpoints. It implements
// service.ingestClient.
type Client struct {
	baseURL string
	http    *http.Client
}

// New builds a Client targeting baseURL, bounding each call by timeout.
func New(baseURL string, timeout time.Duration) *Client {
	return &Client{
		baseURL: baseURL,
		http:    &http.Client{Timeout: timeout},
	}
}

// Ingest POSTs to the downstream endpoint for source, forwarding the caller's
// Authorization header and the position as lat/lon query parameters. It
// translates the HTTP outcome into a transport-agnostic service.IngestOutcome:
// any 2xx is OK, 401 is Unauthorized, everything else is an error.
func (c *Client) Ingest(ctx context.Context, source, authHeader string, lat, lng float64) service.IngestOutcome {
	path, ok := sourcePaths[source]
	if !ok {
		return service.IngestOutcome{Err: fmt.Errorf("ingest: unknown source %q", source)}
	}

	q := url.Values{}
	q.Set("lat", strconv.FormatFloat(lat, 'f', -1, 64))
	q.Set("lon", strconv.FormatFloat(lng, 'f', -1, 64))
	endpoint := c.baseURL + path + "?" + q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return service.IngestOutcome{Err: fmt.Errorf("ingest %s: build request: %w", source, err)}
	}
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return service.IngestOutcome{Err: fmt.Errorf("ingest %s: %w", source, err)}
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return service.IngestOutcome{OK: true}
	case resp.StatusCode == http.StatusUnauthorized:
		return service.IngestOutcome{Unauthorized: true}
	default:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return service.IngestOutcome{Err: fmt.Errorf("ingest %s: downstream %d: %s", source, resp.StatusCode, string(body))}
	}
}
