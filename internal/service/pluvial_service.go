package service

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/Davi-OS/rain-saver/internal/domain"
	"github.com/Davi-OS/rain-saver/internal/repository"
)

const rainfallWindowMonths = 12

type PluvialService struct {
	stations repository.WeatherStationRepository
}

func NewPluvialService(stations repository.WeatherStationRepository) *PluvialService {
	return &PluvialService{stations: stations}
}

// Calculate finds the INMET station nearest to the coordinates and reads its
// last 12 months of rainfall — already compiled per month by the ingestion
// side, so no bucketing happens here. Captured liters are area_m2 *
// rainfall_mm per month (1mm over 1m² == 1L). Nothing is stored; the result
// reports which station fed it and how far away it is. Returns
// ErrNoStationAvailable if no weather station is registered at all.
func (s *PluvialService) Calculate(ctx context.Context, latitude, longitude, areaM2 float64) (*domain.PluvialEconomy, error) {
	station, distanceKm, err := s.stations.Nearest(ctx, latitude, longitude)
	if errors.Is(err, repository.ErrNotFound) {
		return nil, ErrNoStationAvailable
	}
	if err != nil {
		return nil, err
	}

	monthly, err := s.stations.MonthlyRainfall(ctx, station.Code, rainfallWindowMonths)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	pe := &domain.PluvialEconomy{
		AreaM2:      areaM2,
		PeriodStart: now.AddDate(-1, 0, 0),
		PeriodEnd:   now,
		CreatedAt:   now,
		StationCode: station.Code,
		DistanceKm:  roundToTwoDecimals(distanceKm),
	}

	months := make([]domain.PluvialMonthlyCaptation, len(monthly))
	for i, m := range monthly {
		months[i] = domain.PluvialMonthlyCaptation{
			Year:           m.Year,
			Month:          m.Month,
			RainfallMM:     m.RainfallMM,
			CapturedLiters: roundToTwoDecimals(areaM2 * m.RainfallMM),
		}
	}

	pe.MonthlyCaptation = months
	return pe, nil
}

func roundToTwoDecimals(v float64) float64 {
	return math.Round(v*100) / 100
}
