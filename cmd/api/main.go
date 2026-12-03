package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Davi-OS/rain-saver/internal/config"
	"github.com/Davi-OS/rain-saver/internal/geocoding"
	rainhttp "github.com/Davi-OS/rain-saver/internal/http"
	"github.com/Davi-OS/rain-saver/internal/repository/postgres"
	"github.com/Davi-OS/rain-saver/internal/service"
)

func main() {
	cfg := config.Load()
	ctx := context.Background()

	pool, err := postgres.NewPool(ctx, cfg.DSN())
	if err != nil {
		log.Fatalf("connect to postgres: %v", err)
	}
	defer pool.Close()

	stationRepo := postgres.NewWeatherStationRepository(pool)

	geocodeSvc := service.NewGeocodeService(geocoding.NewNominatim(cfg.GeocoderURL, cfg.GeocoderUserAgent))
	pluvialSvc := service.NewPluvialService(stationRepo)
	solarSvc := service.NewSolarService(stationRepo)
	stationSvc := service.NewStationService(stationRepo)

	handler := rainhttp.NewServer(geocodeSvc, pluvialSvc, solarSvc, stationSvc, cfg.CORSAllowedOrigins)

	httpServer := &http.Server{
		Addr:         cfg.Addr(),
		Handler:      handler,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("rain-saver listening on %s (docs at %s/docs)", cfg.Addr(), cfg.Addr())
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("graceful shutdown failed: %v", err)
	}
}
