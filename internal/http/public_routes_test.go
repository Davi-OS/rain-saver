package http_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Davi-OS/rain-saver/internal/domain"
	"github.com/Davi-OS/rain-saver/internal/geocoding"
	rainhttp "github.com/Davi-OS/rain-saver/internal/http"
	"github.com/Davi-OS/rain-saver/internal/repository"
	"github.com/Davi-OS/rain-saver/internal/service"
)

type stubWeather struct {
	repository.WeatherStationRepository
	err error
}

func (s stubWeather) Nearest(context.Context, float64, float64) (*domain.WeatherStation, float64, error) {
	return &domain.WeatherStation{Code: "A807"}, 8.2, s.err
}

func (s stubWeather) NearestWithSolar(ctx context.Context, lat, lng float64) (*domain.WeatherStation, float64, error) {
	return s.Nearest(ctx, lat, lng)
}

func (s stubWeather) MonthlyRainfall(context.Context, string, int) ([]domain.StationMonthlyRainfall, error) {
	return []domain.StationMonthlyRainfall{{Year: 2026, Month: 4, RainfallMM: 150}}, nil
}

func (s stubWeather) MonthlySolar(context.Context, string, int) ([]domain.StationMonthlySolar, error) {
	return []domain.StationMonthlySolar{{Year: 2026, Month: 4, AvgDailyKWhM2: 5}}, nil
}

type stubGeocoder struct{ err error }

func (s stubGeocoder) Geocode(context.Context, geocoding.Address) (geocoding.Point, error) {
	return geocoding.Point{Latitude: -25.44, Longitude: -49.24}, s.err
}

func newPublicServer(weather stubWeather, geo stubGeocoder) http.Handler {
	return rainhttp.NewServer(service.NewGeocodeService(geo), service.NewPluvialService(weather), service.NewSolarService(weather), nil, nil)
}

func post(h http.Handler, path, body, forwardedFor string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if forwardedFor != "" {
		req.Header.Set("X-Forwarded-For", forwardedFor)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// Exactly what the front-end sends.
const (
	geocodeBody = `{"logradouro":"Rua das Acácias","number":"120","bairro":"Jardim Botânico","cep":"80210-000","cidade":"Curitiba","estado":"PR"}`
	pluvialBody = `{"latitude":-25.44,"longitude":-49.24,"area_m2":90}`
	solarBody   = `{"latitude":0,"longitude":0,"panel_power_w":550,"panel_count":6,"tariff_brl_per_kwh":0.95}`
)

func TestPublicRoutes_Success(t *testing.T) {
	srv := newPublicServer(stubWeather{}, stubGeocoder{})

	for path, c := range map[string]struct {
		body, field string
		want        float64
	}{
		"/geocode":         {geocodeBody, "latitude", -25.44},
		"/pluvial-economy": {pluvialBody, "area_m2", 90},
		"/solar-economy":   {solarBody, "total_kwh", 420.75}, // 3.3 kWp × 5 × 30 × 0.85
	} {
		rec := post(srv, path, c.body, "")
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, body %s", path, rec.Code, rec.Body.String())
		}
		if got[c.field] != c.want {
			t.Errorf("%s: %s = %v, want %v", path, c.field, got[c.field], c.want)
		}
		for _, gone := range []string{"id", "endereco_id"} {
			if _, ok := got[gone]; ok {
				t.Errorf("%s: response still has %q", path, gone)
			}
		}
	}
}

func TestPublicRoutes_InvalidBodies(t *testing.T) {
	for _, c := range []struct{ path, body string }{
		{"/geocode", `{"logradouro":"Rua A"}`},
		{"/pluvial-economy", `{"area_m2":90}`},
		{"/pluvial-economy", `{"latitude":91,"longitude":0,"area_m2":90}`},
		{"/pluvial-economy", `{"latitude":0,"longitude":0,"area_m2":0}`},
		{"/pluvial-economy", `{"latitude":0,"longitude":0,"area_m2":1,"extra":1}`},
		{"/solar-economy", `{"latitude":0,"longitude":0,"panel_power_w":1001,"panel_count":1}`},
		{"/solar-economy", `{"latitude":0,"longitude":0,"panel_power_w":550,"panel_count":0}`},
	} {
		rec := post(newPublicServer(stubWeather{}, stubGeocoder{}), c.path, c.body, "")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s %s: status %d, want 400", c.path, c.body, rec.Code)
		}
	}
}

func TestPublicRoutes_Failures(t *testing.T) {
	noData := stubWeather{err: repository.ErrNotFound}
	for _, c := range []struct {
		srv        http.Handler
		path, body string
		status     int
		prefix     string
	}{
		{newPublicServer(noData, stubGeocoder{}), "/pluvial-economy", pluvialBody, 503, "no weather"},
		{newPublicServer(noData, stubGeocoder{}), "/solar-economy", solarBody, 503, "no weather"},
		{newPublicServer(noData, stubGeocoder{err: geocoding.ErrNotFound}), "/geocode", geocodeBody, 422, "address"},
		// The front tells a geocoder outage apart by this prefix.
		{newPublicServer(noData, stubGeocoder{err: geocoding.ErrUnavailable}), "/geocode", geocodeBody, 503, "geocoding"},
	} {
		rec := post(c.srv, c.path, c.body, "")
		if rec.Code != c.status || !strings.HasPrefix(rec.Body.String(), `{"error":"`+c.prefix) {
			t.Errorf("%s: %d %s, want %d %q…", c.path, rec.Code, rec.Body.String(), c.status, c.prefix)
		}
	}
}

func TestPublicRoutes_RateLimitPerIP(t *testing.T) {
	srv := newPublicServer(stubWeather{}, stubGeocoder{})

	// The client forges the first entry; the ingress appends the real one.
	for i, forged := range []string{"1.1.1.1", "2.2.2.2", "3.3.3.3", "4.4.4.4", "5.5.5.5"} {
		if rec := post(srv, "/geocode", geocodeBody, forged+", 203.0.113.7"); rec.Code != http.StatusOK {
			t.Fatalf("request %d: status %d", i+1, rec.Code)
		}
	}
	if rec := post(srv, "/geocode", geocodeBody, "6.6.6.6, 203.0.113.7"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("6th request: status %d, want 429", rec.Code)
	}
	if rec := post(srv, "/geocode", geocodeBody, "198.51.100.9"); rec.Code != http.StatusOK {
		t.Errorf("another IP: status %d, want 200", rec.Code)
	}
	if rec := post(srv, "/pluvial-economy", pluvialBody, "203.0.113.7"); rec.Code != http.StatusOK {
		t.Errorf("calculations have their own bucket: status %d", rec.Code)
	}
}
