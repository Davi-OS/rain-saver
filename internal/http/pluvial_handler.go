package http

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Davi-OS/rain-saver/internal/domain"
	"github.com/Davi-OS/rain-saver/internal/service"
)

// coordinates is embedded in the calculation requests. Pointers so that 0 is a
// valid value but a missing field is not.
type coordinates struct {
	Latitude  *float64 `json:"latitude" binding:"required,gte=-90,lte=90"`
	Longitude *float64 `json:"longitude" binding:"required,gte=-180,lte=180"`
}

type pluvialCalculationRequest struct {
	coordinates
	AreaM2 float64 `json:"area_m2" binding:"required,gt=0"`
}

type monthlyCaptationResponse struct {
	Year           int     `json:"year"`
	Month          int     `json:"month"`
	RainfallMM     float64 `json:"rainfall_mm"`
	CapturedLiters float64 `json:"captured_liters"`
}

type pluvialEconomyResponse struct {
	AreaM2           float64                    `json:"area_m2"`
	PeriodStart      time.Time                  `json:"period_start"`
	PeriodEnd        time.Time                  `json:"period_end"`
	CreatedAt        time.Time                  `json:"created_at"`
	StationCode      string                     `json:"station_code"`
	DistanceKm       float64                    `json:"distance_km"`
	MonthlyCaptation []monthlyCaptationResponse `json:"monthly_captation"`
}

func pluvialEconomyToResponse(pe *domain.PluvialEconomy) pluvialEconomyResponse {
	months := make([]monthlyCaptationResponse, len(pe.MonthlyCaptation))
	for i, m := range pe.MonthlyCaptation {
		months[i] = monthlyCaptationResponse{
			Year:           m.Year,
			Month:          m.Month,
			RainfallMM:     m.RainfallMM,
			CapturedLiters: m.CapturedLiters,
		}
	}
	return pluvialEconomyResponse{
		AreaM2:           pe.AreaM2,
		PeriodStart:      pe.PeriodStart,
		PeriodEnd:        pe.PeriodEnd,
		CreatedAt:        pe.CreatedAt,
		StationCode:      pe.StationCode,
		DistanceKm:       pe.DistanceKm,
		MonthlyCaptation: months,
	}
}

func (s *Server) handleCalculatePluvialEconomy(c *gin.Context) {
	var req pluvialCalculationRequest
	if err := decodeJSON(c, &req); err != nil {
		writeError(c, http.StatusBadRequest, "invalid request body")
		return
	}

	pe, err := s.pluvial.Calculate(c.Request.Context(), *req.Latitude, *req.Longitude, req.AreaM2)
	if errors.Is(err, service.ErrNoStationAvailable) {
		writeError(c, http.StatusServiceUnavailable, "no weather station available")
		return
	}
	if err != nil {
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}

	writeJSON(c, http.StatusOK, pluvialEconomyToResponse(pe))
}
