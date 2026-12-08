package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"

	"glide/dispatch/city"
	"glide/internal/auth"
	"glide/internal/httpx"
)

const (
	positions = "drivers:geo"
	// A driver who has not reported for this long is treated as offline.
	onlineFor    = 10 * time.Second
	searchMetres = 3000
)

func seenKey(id string) string { return "driver:seen:" + id }

// drivers keeps live driver positions in Redis. Losing them is harmless: they report again.
type drivers struct{ cache *redis.Client }

type nearby struct {
	ID string
	city.Point
}

func (d *drivers) routes(mux *http.ServeMux, signer *auth.Signer) {
	mux.HandleFunc("POST /drivers/location", signer.Require(auth.Driver, func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Lat *float64 `json:"lat"`
			Lon *float64 `json:"lon"`
		}
		if !httpx.Decode(w, r, &p) {
			return
		}
		if p.Lat == nil || p.Lon == nil || *p.Lat < -85 || *p.Lat > 85 || *p.Lon < -180 || *p.Lon > 180 {
			httpx.Error(w, http.StatusBadRequest, "invalid_coordinates")
			return
		}
		// The id comes from the session, so a driver can only move themselves.
		if err := d.report(r.Context(), auth.From(r.Context()).UserID, city.Point{Lat: *p.Lat, Lon: *p.Lon}); err != nil {
			log.Printf("location: %v", err)
			httpx.Error(w, http.StatusServiceUnavailable, "locations_unavailable")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	// Riders see where cars are, never who they are.
	mux.HandleFunc("GET /drivers/near", signer.Require(auth.Rider, func(w http.ResponseWriter, r *http.Request) {
		at, ok := parsePoint(r.URL.Query().Get("at"))
		if !ok {
			httpx.Error(w, http.StatusBadRequest, "invalid_coordinates")
			return
		}
		found, err := d.near(r.Context(), at)
		if err != nil {
			log.Printf("nearby: %v", err)
			httpx.Error(w, http.StatusServiceUnavailable, "locations_unavailable")
			return
		}
		cars := []city.Point{}
		for _, driver := range found[:min(len(found), 20)] {
			cars = append(cars, driver.Point)
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"cars": cars})
	}))
	mux.HandleFunc("POST /drivers/offline", signer.Require(auth.Driver, func(w http.ResponseWriter, r *http.Request) {
		id := auth.From(r.Context()).UserID
		pipe := d.cache.TxPipeline()
		pipe.Del(r.Context(), seenKey(id))
		pipe.ZRem(r.Context(), positions, id)
		if _, err := pipe.Exec(r.Context()); err != nil {
			log.Printf("offline: %v", err)
			httpx.Error(w, http.StatusServiceUnavailable, "locations_unavailable")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

func (d *drivers) report(ctx context.Context, id string, p city.Point) error {
	pipe := d.cache.TxPipeline()
	pipe.GeoAdd(ctx, positions, &redis.GeoLocation{Name: id, Latitude: p.Lat, Longitude: p.Lon})
	pipe.Set(ctx, seenKey(id), 1, onlineFor)
	_, err := pipe.Exec(ctx)
	return err
}

// position returns an online driver's last reported position.
func (d *drivers) position(ctx context.Context, id string) (city.Point, bool, error) {
	online, err := d.cache.Exists(ctx, seenKey(id)).Result()
	if err != nil || online == 0 {
		return city.Point{}, false, err
	}
	found, err := d.cache.GeoPos(ctx, positions, id).Result()
	if err != nil || len(found) == 0 || found[0] == nil {
		return city.Point{}, false, err
	}
	return city.Point{Lat: found[0].Latitude, Lon: found[0].Longitude}, true, nil
}

// near returns online drivers around p, closest first in a straight line.
func (d *drivers) near(ctx context.Context, p city.Point) ([]nearby, error) {
	found, err := d.cache.GeoSearchLocation(ctx, positions, &redis.GeoSearchLocationQuery{
		GeoSearchQuery: redis.GeoSearchQuery{Latitude: p.Lat, Longitude: p.Lon, Radius: searchMetres, RadiusUnit: "m", Sort: "ASC"},
		WithCoord:      true,
	}).Result()
	if err != nil || len(found) == 0 {
		return nil, err
	}
	keys := make([]string, len(found))
	for i, f := range found {
		keys[i] = seenKey(f.Name)
	}
	seen, err := d.cache.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	var online []nearby
	for i, f := range found {
		if seen[i] != nil {
			online = append(online, nearby{f.Name, city.Point{Lat: f.Latitude, Lon: f.Longitude}})
		}
	}
	return online, nil
}
