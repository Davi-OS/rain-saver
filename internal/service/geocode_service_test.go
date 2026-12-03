package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Davi-OS/rain-saver/internal/geocoding"
)

type fakeGeocoder struct {
	point geocoding.Point
	err   error
	got   geocoding.Address
}

func (f *fakeGeocoder) Geocode(_ context.Context, a geocoding.Address) (geocoding.Point, error) {
	f.got = a
	return f.point, f.err
}

func TestGeocodeService_LocateNormalizesTheAddress(t *testing.T) {
	geo := &fakeGeocoder{point: geocoding.Point{Latitude: -25.4, Longitude: -49.2}}

	p, err := NewGeocodeService(geo).Locate(context.Background(), geocoding.Address{Logradouro: " Rua A ", Number: "1", Cidade: "Curitiba ", Estado: "pr"})
	if err != nil || p != geo.point {
		t.Fatalf("Locate() = %v, %v", p, err)
	}
	if geo.got.Logradouro != "Rua A" || geo.got.Cidade != "Curitiba" || geo.got.Estado != "PR" {
		t.Errorf("geocoder got %+v", geo.got)
	}
}

func TestGeocodeService_LocateErrors(t *testing.T) {
	for name, tt := range map[string]struct{ in, want error }{
		"not found":   {geocoding.ErrNotFound, ErrAddressNotFound},
		"unavailable": {geocoding.ErrUnavailable, ErrGeocodingUnavailable},
		"timeout":     {context.DeadlineExceeded, ErrGeocodingUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NewGeocodeService(&fakeGeocoder{err: tt.in}).Locate(context.Background(), geocoding.Address{})
			if !errors.Is(err, tt.want) {
				t.Errorf("Locate() error = %v, want %v", err, tt.want)
			}
		})
	}
}
