package http

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Davi-OS/rain-saver/internal/service"
)

type Server struct {
	router   *gin.Engine
	geocoder *service.GeocodeService
	pluvial  *service.PluvialService
	solar    *service.SolarService
	stations *service.StationService
}

// allowedOrigins configures CORS for browser clients (empty disables it).
func NewServer(geocoder *service.GeocodeService, pluvial *service.PluvialService, solar *service.SolarService, stations *service.StationService, allowedOrigins []string) *Server {
	gin.SetMode(gin.ReleaseMode)

	router := gin.New()
	router.Use(gin.Recovery(), corsMiddleware(allowedOrigins), maxBodySizeMiddleware)

	s := &Server{router: router, geocoder: geocoder, pluvial: pluvial, solar: solar, stations: stations}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.router.ServeHTTP(w, r)
}

// routes: everything is public — the site has no accounts. The POST routes
// store nothing and are rate limited per client IP.
func (s *Server) routes() {
	s.router.GET("/openapi.yaml", s.handleOpenAPISpec)
	s.router.GET("/docs", s.handleDocs)
	s.router.GET("/healthz", s.handleHealthz)
	s.router.GET("/estacoes", s.handleListStations)

	// Geocoding is the scarce one: the public Nominatim takes 1 req/s for
	// everyone. The two calculations share a bucket.
	geocodeLimit := rateLimit(10, 5)
	calculationLimit := rateLimit(60, 20)
	s.router.POST("/geocode", geocodeLimit, s.handleGeocode)
	s.router.POST("/pluvial-economy", calculationLimit, s.handleCalculatePluvialEconomy)
	s.router.POST("/solar-economy", calculationLimit, s.handleCalculateSolarEconomy)
}

// maxBodySizeMiddleware caps request bodies at 1MB — Gin has no built-in
// limit.
func maxBodySizeMiddleware(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxRequestBodyBytes)
	c.Next()
}
