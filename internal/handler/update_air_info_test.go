package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/external/ingest"
	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/handler"
	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/service"
)

// downstreamStub stands in for google_AQI_api_service, returning a configured
// status per ingest path.
func downstreamStub(t *testing.T, statusByPath map[string]int, wantAuth string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != wantAuth {
			t.Errorf("downstream got Authorization %q, want %q", got, wantAuth)
		}
		if r.URL.Query().Get("lat") == "" || r.URL.Query().Get("lon") == "" {
			t.Errorf("downstream missing lat/lon: %s", r.URL.RawQuery)
		}
		code, ok := statusByPath[r.URL.Path]
		if !ok {
			code = http.StatusCreated
		}
		w.WriteHeader(code)
	}))
}

func newEngine(baseURL string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	client := ingest.New(baseURL, 5*time.Second)
	svc := service.NewUpdateAirInfoService(client)
	h := handler.NewUpdateAirInfoHandler(svc)

	r := gin.New()
	r.POST("/api/v1/update_air_info", h.UpdateAirInfo)
	return r
}

func do(t *testing.T, r *gin.Engine, target, auth string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestUpdateAirInfo(t *testing.T) {
	const auth = "Bearer test-token"
	const okQuery = "/api/v1/update_air_info?lat=40.17&lng=44.50"

	const (
		aqPath  = "/api/v1/ingest/air-quality"
		wPath   = "/api/v1/ingest/weather"
		envPath = "/api/v1/ingest/environmental"
	)

	t.Run("all succeed -> 200 ok", func(t *testing.T) {
		ds := downstreamStub(t, nil, auth) // default 201 everywhere
		defer ds.Close()
		w := do(t, newEngine(ds.URL), okQuery, auth)

		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
		}
		var resp struct {
			Status  string                          `json:"status"`
			Results map[string]service.SourceResult `json:"results"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if resp.Status != "ok" || len(resp.Results) != 3 {
			t.Fatalf("got status=%q results=%v", resp.Status, resp.Results)
		}
	})

	t.Run("one fails -> 207 partial", func(t *testing.T) {
		ds := downstreamStub(t, map[string]int{envPath: http.StatusBadGateway}, auth)
		defer ds.Close()
		w := do(t, newEngine(ds.URL), okQuery, auth)

		if w.Code != http.StatusMultiStatus {
			t.Fatalf("status = %d, want 207; body=%s", w.Code, w.Body.String())
		}
		var resp struct {
			Status  string                          `json:"status"`
			Results map[string]service.SourceResult `json:"results"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &resp)
		if resp.Status != "partial" {
			t.Fatalf("status field = %q, want partial", resp.Status)
		}
		if resp.Results[service.SourceEnvironmental].Status != "error" {
			t.Fatalf("environmental should be error: %v", resp.Results)
		}
		if resp.Results[service.SourceAirQuality].Status != "ok" {
			t.Fatalf("air_quality should be ok: %v", resp.Results)
		}
	})

	t.Run("all fail non-auth -> 503", func(t *testing.T) {
		ds := downstreamStub(t, map[string]int{
			aqPath: http.StatusBadGateway, wPath: http.StatusBadGateway, envPath: http.StatusInternalServerError,
		}, auth)
		defer ds.Close()
		w := do(t, newEngine(ds.URL), okQuery, auth)

		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503; body=%s", w.Code, w.Body.String())
		}
	})

	t.Run("all unauthorized -> 401", func(t *testing.T) {
		ds := downstreamStub(t, map[string]int{
			aqPath: http.StatusUnauthorized, wPath: http.StatusUnauthorized, envPath: http.StatusUnauthorized,
		}, auth)
		defer ds.Close()
		w := do(t, newEngine(ds.URL), okQuery, auth)

		if w.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401; body=%s", w.Code, w.Body.String())
		}
	})

	t.Run("missing token -> 401 without calling downstream", func(t *testing.T) {
		called := false
		ds := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
		defer ds.Close()
		w := do(t, newEngine(ds.URL), okQuery, "")

		if w.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", w.Code)
		}
		if called {
			t.Fatal("downstream should not be called when token is missing")
		}
	})

	t.Run("invalid lat -> 400", func(t *testing.T) {
		ds := downstreamStub(t, nil, auth)
		defer ds.Close()
		w := do(t, newEngine(ds.URL), "/api/v1/update_air_info?lat=999&lng=44.5", auth)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "lat") {
			t.Fatalf("expected lat error, got %s", w.Body.String())
		}
	})
}
