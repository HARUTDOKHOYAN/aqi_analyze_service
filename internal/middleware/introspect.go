// Package middleware provides Gin middleware.
package middleware

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/authclaims"
	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/config"
	"github.com/gin-gonic/gin"
)

// cacheEntry is a positive introspection result trusted until expiresAt.
type cacheEntry struct {
	userID    string
	expiresAt time.Time
}

// introspector validates incoming Bearer tokens by delegating to auth-service's
// introspection endpoint, caching positive results for a short TTL.
type introspector struct {
	url      string
	cacheTTL time.Duration
	http     *http.Client

	mu    sync.Mutex
	cache map[string]cacheEntry
}

// Introspect returns Gin middleware that authenticates each request by asking
// auth-service to validate the Bearer token (RFC 7662 introspection). Positive
// results are cached per token for min(cacheTTL, token-remaining-life) so the
// steady state isn't one network hop per request.
//
// It FAILS CLOSED: a missing token, an inactive token, or an unreachable
// auth-service (with no cached result) all reject the request rather than
// letting it through. On success it sets the user id in the context under
// authclaims.UserIDClaim.
func Introspect(cfg *config.Config) gin.HandlerFunc {
	in := &introspector{
		url:      cfg.AuthIntrospectURL,
		cacheTTL: cfg.IntrospectCacheTTL,
		http:     &http.Client{Timeout: 5 * time.Second},
		cache:    make(map[string]cacheEntry),
	}
	return in.handle
}

func (in *introspector) handle(c *gin.Context) {
	token := strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ")
	if token == "" {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	if uid, ok := in.fromCache(token); ok {
		c.Set(authclaims.UserIDClaim, uid)
		c.Next()
		return
	}

	resp, err := in.call(c.Request.Context(), token)
	if err != nil {
		// auth-service unreachable and nothing cached -> fail closed.
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "auth service unavailable"})
		return
	}
	if !resp.Active || resp.UserID == "" {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	in.store(token, resp)
	c.Set(authclaims.UserIDClaim, resp.UserID)
	c.Next()
}

// cacheKey hashes the token so raw secrets are never used as map keys or logged.
func cacheKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (in *introspector) fromCache(token string) (string, bool) {
	key := cacheKey(token)
	in.mu.Lock()
	defer in.mu.Unlock()
	e, ok := in.cache[key]
	if !ok {
		return "", false
	}
	if time.Now().After(e.expiresAt) {
		delete(in.cache, key)
		return "", false
	}
	return e.userID, true
}

func (in *introspector) store(token string, resp authclaims.IntrospectResponse) {
	// Trust for cacheTTL, but never past the token's own expiry — a revoked or
	// expired token must not outlive its real lifetime in our cache.
	ttl := in.cacheTTL
	if resp.Exp > 0 {
		if untilExp := time.Until(time.Unix(resp.Exp, 0)); untilExp < ttl {
			ttl = untilExp
		}
	}
	if ttl <= 0 {
		return
	}
	in.mu.Lock()
	in.cache[cacheKey(token)] = cacheEntry{userID: resp.UserID, expiresAt: time.Now().Add(ttl)}
	in.mu.Unlock()
}

func (in *introspector) call(ctx context.Context, token string) (authclaims.IntrospectResponse, error) {
	body, err := json.Marshal(authclaims.IntrospectRequest{Token: token})
	if err != nil {
		return authclaims.IntrospectResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, in.url, bytes.NewReader(body))
	if err != nil {
		return authclaims.IntrospectResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := in.http.Do(req)
	if err != nil {
		return authclaims.IntrospectResponse{}, err
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return authclaims.IntrospectResponse{}, fmt.Errorf("introspect: auth-service returned %d", res.StatusCode)
	}

	var out authclaims.IntrospectResponse
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return authclaims.IntrospectResponse{}, err
	}
	return out, nil
}
