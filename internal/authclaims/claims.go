// Package authclaims defines the identity contract between auth-service and
// this service.
//
// IMPORTANT: this file mirrors the same contract in aircase-auth-service and
// google_AQI_api_service (there is no shared module). The JSON shapes must stay
// byte-for-byte identical across all copies — any change here is a breaking
// change to token introspection.
package authclaims

// UserIDClaim is the gin.Context key under which the authenticated user's
// hex-encoded Mongo ObjectID is stored after a successful introspection.
const UserIDClaim = "user_id"

// IntrospectRequest is the body of POST /api/v1/auth/introspect.
type IntrospectRequest struct {
	Token string `json:"token"`
}

// IntrospectResponse is the reply from POST /api/v1/auth/introspect
// (RFC 7662-style). When Active is false the other fields are omitted.
type IntrospectResponse struct {
	Active bool   `json:"active"`
	UserID string `json:"user_id,omitempty"` // hex-encoded Mongo ObjectID
	Exp    int64  `json:"exp,omitempty"`     // token expiry, Unix seconds
}
