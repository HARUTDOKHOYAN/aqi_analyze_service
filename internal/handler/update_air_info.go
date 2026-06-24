package handler

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/HARUTDOKHOYAN/aqi_analyze_service/internal/service"
)

// airInfoUpdater is the port the handler depends on: refresh all air-data
// sources for a position, forwarding the caller's Authorization header.
type airInfoUpdater interface {
	Update(ctx context.Context, authHeader string, lat, lng float64) service.UpdateResult
}

// UpdateAirInfoHandler is the driving (inbound) adapter for POST
// /api/v1/update_air_info.
type UpdateAirInfoHandler struct {
	svc airInfoUpdater
}

// NewUpdateAirInfoHandler builds an UpdateAirInfoHandler.
func NewUpdateAirInfoHandler(svc airInfoUpdater) *UpdateAirInfoHandler {
	return &UpdateAirInfoHandler{svc: svc}
}

// updateAirInfoResponse is the aggregated payload returned to the client.
type updateAirInfoResponse struct {
	Status   string                         `json:"status"`
	Position position                       `json:"position"`
	Results  map[string]service.SourceResult `json:"results"`
}

type position struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// UpdateAirInfo godoc
// @Summary      Update air info for a GPS position
// @Description  Receives device GPS coordinates and refreshes the air-quality, weather and environmental data for that point by fanning out to google_AQI_api_service's ingest endpoints in parallel. Returns an aggregated per-source status.
// @Tags         air-info
// @Produce      json
// @Security     BearerAuth
// @Param        lat  query     number  true  "GPS latitude (-90..90)"
// @Param        lng  query     number  true  "GPS longitude (-180..180)"
// @Success      200  {object}  updateAirInfoResponse  "all sources updated"
// @Success      207  {object}  updateAirInfoResponse  "some sources updated"
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      503  {object}  updateAirInfoResponse  "no source could be updated"
// @Router       /api/v1/update_air_info [post]
func (h *UpdateAirInfoHandler) UpdateAirInfo(c *gin.Context) {
	authHeader := c.GetHeader("Authorization")
	if strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer ")) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing or empty Authorization bearer token"})
		return
	}

	lat, lng, ok := parseLatLng(c)
	if !ok {
		return
	}

	result := h.svc.Update(c.Request.Context(), authHeader, lat, lng)

	resp := updateAirInfoResponse{
		Position: position{Lat: lat, Lng: lng},
		Results:  result.Results,
	}

	switch {
	case result.AllSucceeded():
		resp.Status = "ok"
		c.JSON(http.StatusOK, resp)
	case result.Unauthorized():
		// Every source rejected the token — surface it as a clean 401.
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
	case result.NoneSucceeded():
		resp.Status = "error"
		c.JSON(http.StatusServiceUnavailable, resp)
	default:
		resp.Status = "partial"
		c.JSON(http.StatusMultiStatus, resp)
	}
}

// parseLatLng reads and validates the lat/lng query parameters, writing a 400
// and returning ok=false when either is missing or out of range.
func parseLatLng(c *gin.Context) (lat, lng float64, ok bool) {
	lat, err := strconv.ParseFloat(c.Query("lat"), 64)
	if err != nil || lat < -90 || lat > 90 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid or missing 'lat' (-90..90)"})
		return 0, 0, false
	}
	lng, err = strconv.ParseFloat(c.Query("lng"), 64)
	if err != nil || lng < -180 || lng > 180 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid or missing 'lng' (-180..180)"})
		return 0, 0, false
	}
	return lat, lng, true
}
