package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"glide/internal/auth"
	"glide/internal/httpx"
)

const (
	quoteLifetime = 5 * time.Minute
	offerLifetime = 15 * time.Second
	minTripMeters = 100
)

// transition is one allowed state change. Anything not listed here is rejected.
type transition struct {
	from []string
	to   string
}

var transitions = map[string]transition{
	// dispatch
	"offer":      {[]string{"requested"}, "offered"},
	"expire":     {[]string{"offered"}, "requested"},
	"no-drivers": {[]string{"requested"}, "no_drivers"},
	// driver
	"accept":   {[]string{"offered"}, "accepted"},
	"decline":  {[]string{"offered"}, "requested"},
	"arrive":   {[]string{"accepted"}, "arriving"},
	"start":    {[]string{"arriving"}, "in_progress"},
	"complete": {[]string{"in_progress"}, "completed"},
	// dispatch, when the driver has vanished
	"release": {[]string{"accepted", "arriving"}, "requested"},
	"abandon": {[]string{"in_progress"}, "cancelled"},
	// rider
	"cancel": {[]string{"requested", "offered", "accepted", "arriving"}, "cancelled"},
}

type assigned struct {
	Name  string `json:"name"`
	Model string `json:"model"`
	Plate string `json:"plate"`
}

type trip struct {
	ID             string     `json:"id"`
	Status         string     `json:"status"`
	RiderID        string     `json:"riderId"`
	DriverID       string     `json:"driverId,omitempty"`
	Driver         *assigned  `json:"driver,omitempty"` // shown once the driver has accepted
	Pickup         point      `json:"pickup"`
	Dropoff        point      `json:"dropoff"`
	DistanceMeters int        `json:"distanceMeters"`
	Duration       int        `json:"durationSeconds"`
	Fare           int        `json:"fare"`
	SurgePercent   int        `json:"surgePercent"`
	Paid           bool       `json:"paid"`
	OfferExpiresAt *time.Time `json:"offerExpiresAt,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
}

const selectTrip = `SELECT t.id, t.status, t.rider_id, coalesce(t.driver_id::text,''),
	q.pickup_lat, q.pickup_lon, q.pickup_name, q.dropoff_lat, q.dropoff_lon, q.dropoff_name,
	q.distance_m, q.duration_s, q.fare, p.trip_id IS NOT NULL, t.offer_expires_at, t.created_at,
	coalesce(u.name,''), coalesce(d.vehicle,''), coalesce(d.plate,''), q.surge_percent
	FROM trips t JOIN quotes q ON q.id = t.quote_id LEFT JOIN payments p ON p.trip_id = t.id
	LEFT JOIN users u ON u.id = t.driver_id LEFT JOIN drivers d ON d.user_id = t.driver_id`

func scanTrip(row pgx.Row) (trip, error) {
	var t trip
	var driver assigned
	err := row.Scan(&t.ID, &t.Status, &t.RiderID, &t.DriverID,
		&t.Pickup.Lat, &t.Pickup.Lon, &t.Pickup.Name, &t.Dropoff.Lat, &t.Dropoff.Lon, &t.Dropoff.Name,
		&t.DistanceMeters, &t.Duration, &t.Fare, &t.Paid, &t.OfferExpiresAt, &t.CreatedAt,
		&driver.Name, &driver.Model, &driver.Plate, &t.SurgePercent)
	if driver.Name != "" && slices.Contains([]string{"accepted", "arriving", "in_progress", "completed"}, t.Status) {
		t.Driver = &driver
	}
	t.CreatedAt = t.CreatedAt.UTC()
	if t.OfferExpiresAt != nil {
		*t.OfferExpiresAt = t.OfferExpiresAt.UTC()
	}
	return t, err
}

type trips struct {
	db            *pgxpool.Pool
	signer        *auth.Signer
	dispatch      dispatchAPI
	internalToken string
}

func (s *trips) routes(mux *http.ServeMux) {
	rider := func(h http.HandlerFunc) http.HandlerFunc { return s.signer.Require(auth.Rider, h) }
	driver := func(h http.HandlerFunc) http.HandlerFunc { return s.signer.Require(auth.Driver, h) }
	mux.HandleFunc("POST /quotes", rider(s.quote))
	mux.HandleFunc("POST /trips", rider(s.book))
	mux.HandleFunc("GET /trips", s.signer.Require("", s.list))
	mux.HandleFunc("GET /trips/{id}", s.signer.Require("", s.get))
	mux.HandleFunc("POST /trips/{id}/cancel", rider(s.act("cancel")))
	for _, action := range []string{"accept", "decline", "arrive", "start", "complete"} {
		mux.HandleFunc("POST /trips/{id}/"+action, driver(s.act(action)))
	}
	mux.HandleFunc("GET /internal/open-trips", s.internal(s.open))
	mux.HandleFunc("GET /internal/recent-pickups", s.internal(s.recentPickups))
	for _, action := range []string{"offer", "expire", "no-drivers", "release", "abandon"} {
		mux.HandleFunc("POST /internal/trips/{id}/"+action, s.internal(s.system(action)))
	}
}

// internal admits only our own services.
func (s *trips) internal(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Internal-Token")), []byte(s.internalToken)) != 1 {
			httpx.Error(w, http.StatusUnauthorized, "not_allowed")
			return
		}
		next(w, r)
	}
}

func validPoint(p point) bool {
	return p.Lat >= -90 && p.Lat <= 90 && p.Lon >= -180 && p.Lon <= 180 && utf8.RuneCountInString(p.Name) <= 120
}

func (s *trips) quote(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Pickup  *point `json:"pickup"`
		Dropoff *point `json:"dropoff"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	if input.Pickup == nil || input.Dropoff == nil || !validPoint(*input.Pickup) || !validPoint(*input.Dropoff) {
		httpx.Error(w, http.StatusBadRequest, "invalid_coordinates")
		return
	}
	from, to := *input.Pickup, *input.Dropoff
	meters, seconds, err := s.dispatch.route(r.Context(), from, to)
	var problem routeError
	if errors.As(err, &problem) {
		httpx.Error(w, http.StatusUnprocessableEntity, problem.code)
		return
	}
	if err != nil {
		log.Printf("route: %v", err)
		httpx.Error(w, http.StatusServiceUnavailable, "routing_unavailable")
		return
	}
	if meters < minTripMeters {
		httpx.Error(w, http.StatusUnprocessableEntity, "trip_too_short")
		return
	}
	var id string
	var expires time.Time
	percent := surgeAt(r.Context(), s.dispatch.surge, from)
	normal := fare(meters, seconds)
	price := surged(normal, percent)
	err = s.db.QueryRow(r.Context(), `INSERT INTO quotes (rider_id, pickup_lat, pickup_lon, pickup_name,
		dropoff_lat, dropoff_lon, dropoff_name, distance_m, duration_s, fare, expires_at, surge_percent)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10, now() + make_interval(secs => $11), $12) RETURNING id, expires_at`,
		auth.From(r.Context()).UserID, from.Lat, from.Lon, from.Name, to.Lat, to.Lon, to.Name,
		meters, seconds, price, quoteLifetime.Seconds(), percent).Scan(&id, &expires)
	if err != nil {
		fail(w, "quote", err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": id, "distanceMeters": meters, "durationSeconds": seconds,
		"fare": price, "normalFare": normal, "surgePercent": percent, "currency": "INR", "expiresAt": expires.UTC()})
}

// book turns a quote into a trip. The client sends only the quote id, never a price.
func (s *trips) book(w http.ResponseWriter, r *http.Request) {
	var input struct {
		QuoteID string `json:"quoteId"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	if !validID(input.QuoteID) {
		httpx.Error(w, http.StatusNotFound, "quote_not_found")
		return
	}
	ctx, riderID := r.Context(), auth.From(r.Context()).UserID

	// A repeat of a successful request gets the same trip back.
	existing := func() bool {
		t, err := scanTrip(s.db.QueryRow(ctx, selectTrip+` WHERE t.quote_id=$1 AND t.rider_id=$2`, input.QuoteID, riderID))
		if err == nil {
			httpx.JSON(w, http.StatusOK, t)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			fail(w, "book", err)
			return true
		}
		return err == nil
	}
	if existing() {
		return
	}
	var expired bool
	err := s.db.QueryRow(ctx, `SELECT expires_at <= now() FROM quotes WHERE id=$1 AND rider_id=$2`, input.QuoteID, riderID).Scan(&expired)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, http.StatusNotFound, "quote_not_found")
		return
	case err != nil:
		fail(w, "book", err)
		return
	case expired:
		httpx.Error(w, http.StatusConflict, "quote_expired")
		return
	}
	var id string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO trips (quote_id, rider_id) VALUES ($1,$2) RETURNING id`, input.QuoteID, riderID).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO trip_events (trip_id, status, action) VALUES ($1,'requested','book')`, id)
		return err
	})
	// The database's unique indexes settle requests that arrive at the same moment.
	if isUnique(err) {
		if !existing() {
			httpx.Error(w, http.StatusConflict, "trip_already_active")
		}
		return
	}
	if err != nil {
		fail(w, "book", err)
		return
	}
	s.respond(w, r.Context(), http.StatusCreated, id)
}

// get shows a trip to its rider or driver. Others get the same answer as for a missing trip.
func (s *trips) get(w http.ResponseWriter, r *http.Request) {
	id, user := r.PathValue("id"), auth.From(r.Context()).UserID
	if !validID(id) {
		httpx.Error(w, http.StatusNotFound, "trip_not_found")
		return
	}
	t, err := scanTrip(s.db.QueryRow(r.Context(), selectTrip+` WHERE t.id=$1 AND (t.rider_id=$2 OR t.driver_id=$2)`, id, user))
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "trip_not_found")
		return
	}
	if err != nil {
		fail(w, "get trip", err)
		return
	}
	httpx.JSON(w, http.StatusOK, t)
}

func (s *trips) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), selectTrip+` WHERE t.rider_id=$1 OR t.driver_id=$1 ORDER BY t.created_at DESC LIMIT 50`,
		auth.From(r.Context()).UserID)
	if err != nil {
		fail(w, "list trips", err)
		return
	}
	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (trip, error) { return scanTrip(row) })
	if err != nil {
		fail(w, "list trips", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"trips": result})
}

// act handles a rider or driver action; who is acting comes from the session.
func (s *trips) act(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor := auth.From(r.Context()).UserID
		if (action == "arrive" || action == "complete") && !s.isThere(w, r, action, actor) {
			return
		}
		s.apply(w, r, action, actor)
	}
}

// isThere refuses "arrived" and "completed" from a driver who is somewhere else, since
// completing a ride takes the rider's money. It writes the reply when it returns false.
func (s *trips) isThere(w http.ResponseWriter, r *http.Request, action, driver string) bool {
	id := r.PathValue("id")
	if !validID(id) {
		return true // apply reports it
	}
	var status string
	var from, to point
	err := s.db.QueryRow(r.Context(), `SELECT t.status, q.pickup_lat, q.pickup_lon, q.dropoff_lat, q.dropoff_lon
		FROM trips t JOIN quotes q ON q.id=t.quote_id WHERE t.id=$1 AND t.driver_id=$2`, id, driver).
		Scan(&status, &from.Lat, &from.Lon, &to.Lat, &to.Lon)
	if errors.Is(err, pgx.ErrNoRows) {
		return true
	}
	if err != nil {
		fail(w, action, err)
		return false
	}
	// A repeat, or an out-of-order action: apply decides.
	if !slices.Contains(transitions[action].from, status) {
		return true
	}
	place := from
	if action == "complete" {
		place = to
	}
	there, err := s.dispatch.driverAt(r.Context(), driver, place)
	if err != nil {
		log.Printf("driver position: %v", err)
		httpx.Error(w, http.StatusServiceUnavailable, "location_unavailable")
		return false
	}
	if !there {
		httpx.Error(w, http.StatusConflict, "not_there")
	}
	return there
}

// system handles dispatch's actions. offer and expire name the driver concerned.
func (s *trips) system(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			DriverID string `json:"driverId"`
		}
		if action != "no-drivers" {
			if !httpx.Decode(w, r, &input) {
				return
			}
			if !validID(input.DriverID) {
				httpx.Error(w, http.StatusBadRequest, "invalid_driver")
				return
			}
		}
		s.apply(w, r, action, input.DriverID)
	}
}

var (
	errMissing    = errors.New("trip_not_found")
	errTransition = errors.New("invalid_transition")
	errExpired    = errors.New("offer_expired")
	errDriver     = errors.New("invalid_driver")
)

// apply performs one transition. actor is the rider or driver, or for dispatch the driver named.
func (s *trips) apply(w http.ResponseWriter, r *http.Request, action, actor string) {
	ctx, id := r.Context(), r.PathValue("id")
	if !validID(id) {
		httpx.Error(w, http.StatusNotFound, errMissing.Error())
		return
	}
	step := transitions[action]
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var status, rider, driver string
		var offerOver bool
		// The row lock makes simultaneous actions on one trip take turns.
		err := tx.QueryRow(ctx, `SELECT status, rider_id, coalesce(driver_id::text,''), coalesce(offer_expires_at <= now(), false)
			FROM trips WHERE id=$1 FOR UPDATE`, id).Scan(&status, &rider, &driver, &offerOver)
		if errors.Is(err, pgx.ErrNoRows) {
			return errMissing
		}
		if err != nil {
			return err
		}
		switch action {
		case "cancel":
			if rider != actor {
				return errMissing
			}
		case "accept", "decline", "arrive", "start", "complete":
			if driver != actor {
				return errMissing
			}
		case "expire", "release", "abandon":
			// The trip may already have moved on to someone else.
			if driver != actor {
				return errTransition
			}
		}
		// A double click repeats an action that already happened: report success, change nothing.
		if status == step.to && slices.Contains([]string{"cancel", "accept", "arrive", "start", "complete"}, action) {
			return nil
		}
		if !slices.Contains(step.from, status) {
			return errTransition
		}
		if action == "accept" && offerOver {
			return errExpired
		}
		next := driver
		switch action {
		case "offer":
			var isDriver bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM drivers WHERE user_id=$1)`, actor).Scan(&isDriver); err != nil {
				return err
			}
			if !isDriver {
				return errDriver
			}
			next = actor
		case "decline", "expire", "release":
			next = ""
		}
		if _, err := tx.Exec(ctx, `UPDATE trips SET status=$2, driver_id=$3, updated_at=now(),
			offer_expires_at = CASE WHEN $2='offered' THEN now() + make_interval(secs => $4) END WHERE id=$1`,
			id, step.to, pgtype.Text{String: next, Valid: next != ""}, offerLifetime.Seconds()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO trip_events (trip_id, status, action, driver_id) VALUES ($1,$2,$3,$4)`,
			id, step.to, action, pgtype.Text{String: actorDriver(next, driver), Valid: actorDriver(next, driver) != ""}); err != nil {
			return err
		}
		if action == "complete" {
			// Fake payment: always succeeds and charges exactly the quoted fare.
			_, err := tx.Exec(ctx, `INSERT INTO payments (trip_id, amount)
				SELECT t.id, q.fare FROM trips t JOIN quotes q ON q.id=t.quote_id WHERE t.id=$1`, id)
			return err
		}
		return nil
	})
	switch {
	case errors.Is(err, errMissing):
		httpx.Error(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errTransition), errors.Is(err, errExpired):
		httpx.Error(w, http.StatusConflict, err.Error())
	case errors.Is(err, errDriver):
		httpx.Error(w, http.StatusBadRequest, err.Error())
	case isUnique(err):
		httpx.Error(w, http.StatusConflict, "driver_busy")
	case err != nil:
		fail(w, action, err)
	case action == "decline":
		w.WriteHeader(http.StatusNoContent)
	default:
		s.respond(w, ctx, http.StatusOK, id)
	}
}

// actorDriver picks the driver an event is about, including one who just left the trip.
func actorDriver(next, previous string) string {
	if next != "" {
		return next
	}
	return previous
}

func (s *trips) respond(w http.ResponseWriter, ctx context.Context, status int, id string) {
	t, err := scanTrip(s.db.QueryRow(ctx, selectTrip+` WHERE t.id=$1`, id))
	if err != nil {
		fail(w, "read trip", err)
		return
	}
	httpx.JSON(w, status, t)
}

func validID(id string) bool {
	var uuid pgtype.UUID
	return len(id) == 36 && uuid.Scan(id) == nil
}

func isUnique(err error) bool {
	var pgError *pgconn.PgError
	return errors.As(err, &pgError) && pgError.Code == "23505"
}
