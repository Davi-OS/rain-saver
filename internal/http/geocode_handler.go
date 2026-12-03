package http

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Davi-OS/rain-saver/internal/geocoding"
	"github.com/Davi-OS/rain-saver/internal/service"
)

// geocodeTimeout stays below the server's 10s WriteTimeout, so a slow or
// queued geocoder still produces a readable 503.
const geocodeTimeout = 8 * time.Second

type geocodeRequest struct {
	Logradouro string `json:"logradouro" binding:"required,max=200"`
	Number     string `json:"number" binding:"required,max=20"`
	Bairro     string `json:"bairro" binding:"max=100"`
	Cep        string `json:"cep" binding:"max=20"`
	Cidade     string `json:"cidade" binding:"max=100"`
	Estado     string `json:"estado" binding:"max=50"`
}

type geocodeResponse struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

func (s *Server) handleGeocode(c *gin.Context) {
	var req geocodeRequest
	if err := decodeJSON(c, &req); err != nil {
		writeError(c, http.StatusBadRequest, "invalid request body")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), geocodeTimeout)
	defer cancel()
	p, err := s.geocoder.Locate(ctx, geocoding.Address{
		Logradouro: req.Logradouro, Number: req.Number, Bairro: req.Bairro,
		Cidade: req.Cidade, Estado: req.Estado, Cep: req.Cep,
	})
	switch {
	case errors.Is(err, service.ErrAddressNotFound):
		writeError(c, http.StatusUnprocessableEntity, "address could not be located")
	case errors.Is(err, service.ErrGeocodingUnavailable):
		writeError(c, http.StatusServiceUnavailable, "geocoding unavailable, try again later")
	case err != nil:
		writeError(c, http.StatusInternalServerError, "internal error")
	default:
		writeJSON(c, http.StatusOK, geocodeResponse{Latitude: p.Latitude, Longitude: p.Longitude})
	}
}
