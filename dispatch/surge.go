package main

import (
	"context"
	"crypto/subtle"
	"log"
	"math"
	"net/http"

	"glide/dispatch/city"
	"glide/internal/httpx"
)

const (
	supplyMetres = 1000 // free drivers this close to a pickup count as supply
	fewRequests  = 3    // below this expected demand, an area is not "busy"
	fairPressure = 1.5  // expected requests per free driver that needs no surge
	surgeStep    = 0.2  // price rise for each further request per driver
	highestSurge = 2.0
)

// surgePercent is a plain rule, not a model, so a price can always be explained:
// the more requests expected for each free driver, the higher, up to double.
func surgePercent(expected float64, freeDrivers int) int {
	pressure := expected / float64(freeDrivers+1)
	if expected < fewRequests || pressure <= fairPressure {
		return 100
	}
	multiplier := math.Min(1+(pressure-fairPressure)*surgeStep, highestSurge)
	return int(math.Round(multiplier*10)) * 10 // steps of 0.1
}

type surge struct {
	forecast func(ctx context.Context) ([]demandCell, error)
	fleet    fleet
	core     coreAPI
	token    string
}

func (s *surge) at(ctx context.Context, p city.Point) (percent int, expected float64, free int, err error) {
	cells, err := s.forecast(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	for _, c := range cells {
		if p.Lat >= c.South && p.Lat < c.North && p.Lon >= c.West && p.Lon < c.East {
			expected = c.Expected
			break
		}
	}
	work, err := s.core.open(ctx)
	if err != nil {
		return 0, 0, 0, err
	}
	busy := map[string]bool{}
	for _, id := range work.BusyDrivers {
		busy[id] = true
	}
	near, err := s.fleet.near(ctx, p)
	if err != nil {
		return 0, 0, 0, err
	}
	for _, driver := range near {
		if !busy[driver.ID] && city.Metres(driver.Point, p) <= supplyMetres {
			free++
		}
	}
	return surgePercent(expected, free), expected, free, nil
}

// Roads can end this far from the exact pin (see city.MaxSnapMetres), plus some slack.
const thereMetres = city.MaxSnapMetres + 50

// routes serves core only: riders learn the surge from their quote.
func (s *surge) routes(mux *http.ServeMux) {
	internal := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Internal-Token")), []byte(s.token)) != 1 {
				httpx.Error(w, http.StatusUnauthorized, "not_allowed")
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("GET /internal/drivers/{id}/at", internal(func(w http.ResponseWriter, r *http.Request) {
		place, ok := parsePoint(r.URL.Query().Get("at"))
		if !ok {
			httpx.Error(w, http.StatusBadRequest, "invalid_coordinates")
			return
		}
		at, online, err := s.fleet.position(r.Context(), r.PathValue("id"))
		if err != nil {
			log.Printf("driver position: %v", err)
			httpx.Error(w, http.StatusServiceUnavailable, "locations_unavailable")
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]bool{"there": online && city.Metres(at, place) <= thereMetres})
	}))
	mux.HandleFunc("GET /internal/surge", internal(func(w http.ResponseWriter, r *http.Request) {
		at, ok := parsePoint(r.URL.Query().Get("at"))
		if !ok {
			httpx.Error(w, http.StatusBadRequest, "invalid_coordinates")
			return
		}
		percent, expected, free, err := s.at(r.Context(), at)
		if err != nil {
			log.Printf("surge: %v", err)
			httpx.Error(w, http.StatusServiceUnavailable, "surge_unavailable")
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"percent": percent, "expected": expected, "freeDrivers": free})
	}))
}
