package service

import (
	"context"
	"errors"
	"strings"

	"github.com/Davi-OS/rain-saver/internal/geocoding"
)

type GeocodeService struct {
	geocoder geocoding.Geocoder
}

func NewGeocodeService(geocoder geocoding.Geocoder) *GeocodeService {
	return &GeocodeService{geocoder: geocoder}
}

// Locate turns an address into coordinates. Nothing about the address is
// stored. Returns ErrAddressNotFound or ErrGeocodingUnavailable.
func (s *GeocodeService) Locate(ctx context.Context, a geocoding.Address) (geocoding.Point, error) {
	p, err := s.geocoder.Geocode(ctx, geocoding.Address{
		Logradouro: strings.TrimSpace(a.Logradouro),
		Number:     strings.TrimSpace(a.Number),
		Bairro:     strings.TrimSpace(a.Bairro),
		Cidade:     strings.TrimSpace(a.Cidade),
		Estado:     strings.ToUpper(strings.TrimSpace(a.Estado)),
		Cep:        strings.TrimSpace(a.Cep),
	})
	switch {
	case errors.Is(err, geocoding.ErrNotFound):
		return geocoding.Point{}, ErrAddressNotFound
	case err != nil:
		return geocoding.Point{}, errors.Join(ErrGeocodingUnavailable, err)
	}
	return p, nil
}
