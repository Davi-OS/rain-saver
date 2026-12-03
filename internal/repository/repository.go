package repository

import (
	"context"
	"errors"

	"github.com/Davi-OS/rain-saver/internal/domain"
)

var ErrNotFound = errors.New("repository: not found")

type WeatherStationRepository interface {
	// Nearest returns the closest station to the given coordinates (via a
	// Haversine distance computed in SQL) and the distance in km.
	// ErrNotFound if no station is registered at all.
	Nearest(ctx context.Context, latitude, longitude float64) (*domain.WeatherStation, float64, error)
	// MonthlyRainfall returns up to the most recent `months` (year, month)
	// rows already compiled for the station, in chronological order. It
	// does not assume the table holds exactly `months` rows — filtering
	// happens at read time, so rain-saver stays decoupled from however the
	// ingestion side decides to retain history.
	MonthlyRainfall(ctx context.Context, stationCode string, months int) ([]domain.StationMonthlyRainfall, error)
	// NearestWithSolar is Nearest restricted to stations with a complete
	// year of solar data: their 12 most recent months, consecutive. Many
	// stations report rainfall but have no working pyranometer, and the
	// ingestor drops months from faulty sensors. ErrNotFound if none
	// qualifies.
	NearestWithSolar(ctx context.Context, latitude, longitude float64) (*domain.WeatherStation, float64, error)
	// MonthlySolar is MonthlyRainfall for station_monthly_solar.
	MonthlySolar(ctx context.Context, stationCode string, months int) ([]domain.StationMonthlySolar, error)
	// List returns every registered station, ordered by code. Empty (not
	// ErrNotFound) when none is registered.
	List(ctx context.Context) ([]domain.WeatherStation, error)
}
