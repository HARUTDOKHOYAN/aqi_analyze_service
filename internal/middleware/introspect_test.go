package middleware_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/authclaims"
	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/config"
	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/middleware"
)

// authStub mimics auth-service's introspection endpoint: it echoes active=true
// with a user id for the configured valid token, active=false otherwise. It
// counts calls so cache behaviour can be asserted.
func authStub(t *testing.T, validToken, userID string, calls *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
		var req authclaims.IntrospectRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		resp := authclaims.IntrospectResponse{}
		if req.Token == validToken {
			resp = authclaims.IntrospectResponse{Active: true, UserID: userID, Exp: time.Now().Add(time.Hour).Unix()}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
}

func engineWith(introspectURL string) (*gin.Engine, *config.Config) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{AuthIntrospectURL: introspectURL, IntrospectCacheTTL: 60 * time.Second}
	r := gin.New()
	v1 := r.Group("/api/v1")
	v1.Use(middleware.Introspect(cfg))
	v1.GET("/probe", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"user_id": c.GetString(authclaims.UserIDClaim)})
	})
	return r, cfg
}

func req(t *testing.T, r *gin.Engine, auth string) *httptest.ResponseRecorder {
	t.Helper()
	rq := httptest.NewRequest(http.MethodGet, "/api/v1/probe", nil)
	if auth != "" {
		rq.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, rq)
	return w
}

func TestIntrospectMiddleware(t *testing.T) {
	const validToken = "good-token"
	const userID = "507f1f77bcf86cd799439011"

	t.Run("valid token passes and sets user id", func(t *testing.T) {
		var calls int32
		auth := authStub(t, validToken, userID, &calls)
		defer auth.Close()
		r, _ := engineWith(auth.URL)

		w := req(t, r, "Bearer "+validToken)
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), userID) {
			t.Fatalf("expected user id %s in body, got %s", userID, w.Body.String())
		}
	})

	t.Run("inactive token -> 401", func(t *testing.T) {
		var calls int32
		auth := authStub(t, validToken, userID, &calls)
		defer auth.Close()
		r, _ := engineWith(auth.URL)

		if w := req(t, r, "Bearer wrong"); w.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", w.Code)
		}
	})

	t.Run("missing token -> 401 without calling auth-service", func(t *testing.T) {
		var calls int32
		auth := authStub(t, validToken, userID, &calls)
		defer auth.Close()
		r, _ := engineWith(auth.URL)

		if w := req(t, r, ""); w.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", w.Code)
		}
		if atomic.LoadInt32(&calls) != 0 {
			t.Fatalf("auth-service called %d times, want 0", calls)
		}
	})

	t.Run("auth-service unreachable -> 503 fail closed", func(t *testing.T) {
		r, _ := engineWith("http://127.0.0.1:0/introspect") // nothing listening
		if w := req(t, r, "Bearer "+validToken); w.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", w.Code)
		}
	})

	t.Run("positive result is cached", func(t *testing.T) {
		var calls int32
		auth := authStub(t, validToken, userID, &calls)
		defer auth.Close()
		r, _ := engineWith(auth.URL)

		for i := range 3 {
			if w := req(t, r, "Bearer "+validToken); w.Code != http.StatusOK {
				t.Fatalf("call %d status = %d, want 200", i, w.Code)
			}
		}
		if got := atomic.LoadInt32(&calls); got != 1 {
			t.Fatalf("auth-service called %d times, want 1 (cached)", got)
		}
	})
}

