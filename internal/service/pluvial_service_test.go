package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Davi-OS/rain-saver/internal/domain"
	"github.com/Davi-OS/rain-saver/internal/repository"
)

func testStation() *domain.WeatherStation {
	return &domain.WeatherStation{Code: "A701", Name: "SAO PAULO - MIRANTE", Latitude: -23.4977, Longitude: -46.6202}
}

func TestPluvialService_CalculateComputesCapturedLiters(t *testing.T) {
	stations := &fakeWeatherStationRepository{
		station:    testStation(),
		distanceKm: 8.456,
		monthly: []domain.StationMonthlyRainfall{
			{StationCode: "A701", Year: 2026, Month: 1, RainfallMM: 20},
			{StationCode: "A701", Year: 2026, Month: 2, RainfallMM: 5},
		},
	}
	svc := NewPluvialService(stations)

	pe, err := svc.Calculate(context.Background(), -23.5, -46.6, 100)
	if err != nil {
		t.Fatalf("Calculate() error = %v", err)
	}
	if pe.StationCode != "A701" {
		t.Errorf("StationCode = %q, want A701", pe.StationCode)
	}
	if pe.DistanceKm != 8.46 {
		t.Errorf("DistanceKm = %v, want 8.46 (rounded)", pe.DistanceKm)
	}
	if len(pe.MonthlyCaptation) != 2 {
		t.Fatalf("got %d months, want 2: %+v", len(pe.MonthlyCaptation), pe.MonthlyCaptation)
	}

	jan := pe.MonthlyCaptation[0]
	if jan.Month != 1 || jan.RainfallMM != 20 || jan.CapturedLiters != 2000 {
		t.Errorf("january bucket = %+v, want month=1 rainfall=20 captured=2000", jan)
	}

	feb := pe.MonthlyCaptation[1]
	if feb.Month != 2 || feb.RainfallMM != 5 || feb.CapturedLiters != 500 {
		t.Errorf("february bucket = %+v, want month=2 rainfall=5 captured=500", feb)
	}
}

func TestPluvialService_CalculateReturnsErrNoStationAvailable(t *testing.T) {
	svc := NewPluvialService(&fakeWeatherStationRepository{nearestErr: repository.ErrNotFound})

	if _, err := svc.Calculate(context.Background(), -23.5, -46.6, 100); !errors.Is(err, ErrNoStationAvailable) {
		t.Errorf("Calculate() error = %v, want ErrNoStationAvailable", err)
	}
}
