package service

import (
	"context"

	"github.com/Davi-OS/rain-saver/internal/domain"
)

type fakeWeatherStationRepository struct {
	station    *domain.WeatherStation
	distanceKm float64
	nearestErr error
	monthly    []domain.StationMonthlyRainfall
	monthlyErr error
	solar      []domain.StationMonthlySolar
}

func (f *fakeWeatherStationRepository) Nearest(ctx context.Context, latitude, longitude float64) (*domain.WeatherStation, float64, error) {
	if f.nearestErr != nil {
		return nil, 0, f.nearestErr
	}
	return f.station, f.distanceKm, nil
}

func (f *fakeWeatherStationRepository) MonthlyRainfall(ctx context.Context, stationCode string, months int) ([]domain.StationMonthlyRainfall, error) {
	return f.monthly, f.monthlyErr
}

func (f *fakeWeatherStationRepository) NearestWithSolar(ctx context.Context, latitude, longitude float64) (*domain.WeatherStation, float64, error) {
	return f.Nearest(ctx, latitude, longitude)
}

func (f *fakeWeatherStationRepository) MonthlySolar(ctx context.Context, stationCode string, months int) ([]domain.StationMonthlySolar, error) {
	return f.solar, f.monthlyErr
}

func (f *fakeWeatherStationRepository) List(ctx context.Context) ([]domain.WeatherStation, error) {
	return nil, nil
}
