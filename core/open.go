package main

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"glide/internal/httpx"
)

// openTrip is what dispatch needs to find a driver.
type openTrip struct {
	ID           string   `json:"id"`
	Status       string   `json:"status"`
	Pickup       point    `json:"pickup"`
	DriverID     string   `json:"driverId,omitempty"`
	OfferExpired bool     `json:"offerExpired"`
	AgeSeconds   float64  `json:"ageSeconds"`
	Tried        []string `json:"tried"` // drivers who declined or let the offer lapse
}

// activeTrip lets dispatch notice a driver who has vanished mid-ride.
type activeTrip struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	DriverID string `json:"driverId"`
}

// open lists trips still waiting for a driver, oldest first, and the drivers who are busy.
// Ages and expiry use the database clock, so services need not agree on the time.
func (s *trips) open(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := s.db.Query(ctx, `SELECT t.id, t.status, q.pickup_lat, q.pickup_lon, coalesce(t.driver_id::text,''),
		coalesce(t.offer_expires_at <= now(), false),
		-- The search clock restarts when a vanished driver's ride is released.
		extract(epoch FROM now() - coalesce((SELECT max(e.at) FROM trip_events e WHERE e.trip_id=t.id AND e.action='release'), t.created_at))::float8,
		ARRAY(SELECT DISTINCT e.driver_id::text FROM trip_events e WHERE e.trip_id=t.id AND e.action IN ('decline','expire','release'))
		FROM trips t JOIN quotes q ON q.id=t.quote_id
		WHERE t.status IN ('requested','offered') ORDER BY t.created_at LIMIT 500`)
	if err != nil {
		fail(w, "open trips", err)
		return
	}
	waiting, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (openTrip, error) {
		var t openTrip
		err := row.Scan(&t.ID, &t.Status, &t.Pickup.Lat, &t.Pickup.Lon, &t.DriverID, &t.OfferExpired, &t.AgeSeconds, &t.Tried)
		return t, err
	})
	if err != nil {
		fail(w, "open trips", err)
		return
	}
	rows, err = s.db.Query(ctx, `SELECT driver_id::text FROM trips WHERE status IN ('offered','accepted','arriving','in_progress')`)
	if err != nil {
		fail(w, "busy drivers", err)
		return
	}
	busy, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		fail(w, "busy drivers", err)
		return
	}
	rows, err = s.db.Query(ctx, `SELECT id::text, status, driver_id::text FROM trips WHERE status IN ('accepted','arriving','in_progress')`)
	if err != nil {
		fail(w, "active trips", err)
		return
	}
	active, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (activeTrip, error) {
		var t activeTrip
		err := row.Scan(&t.ID, &t.Status, &t.DriverID)
		return t, err
	})
	if err != nil {
		fail(w, "active trips", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"trips": waiting, "busyDrivers": busy, "active": active})
}

// recentPickups lists where rides were requested in the last hour, for the demand forecast.
// Only the place and age: nothing about who asked. Each rider counts once, so that one
// person booking and cancelling cannot make an area look busy and raise its prices.
func (s *trips) recentPickups(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `SELECT DISTINCT ON (t.rider_id) q.pickup_lat, q.pickup_lon, extract(epoch FROM now() - t.created_at)::float8 / 60
		FROM trips t JOIN quotes q ON q.id=t.quote_id WHERE t.created_at > now() - interval '1 hour'
		ORDER BY t.rider_id, t.created_at DESC LIMIT 2000`)
	if err != nil {
		fail(w, "recent pickups", err)
		return
	}
	pickups, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (recentPickup, error) {
		var p recentPickup
		err := row.Scan(&p.Lat, &p.Lon, &p.MinutesAgo)
		return p, err
	})
	if err != nil {
		fail(w, "recent pickups", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"pickups": pickups})
}

type recentPickup struct {
	Lat        float64 `json:"lat"`
	Lon        float64 `json:"lon"`
	MinutesAgo float64 `json:"minutesAgo"`
}
