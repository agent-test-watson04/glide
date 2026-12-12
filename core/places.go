package main

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"glide/internal/auth"
	"glide/internal/httpx"
)

const maxSavedPlaces = 10

type savedPlace struct {
	ID      string  `json:"id"`
	Label   string  `json:"label"`
	Address string  `json:"address"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
}

type savedPlaces struct {
	db     *pgxpool.Pool
	signer *auth.Signer
}

func (s *savedPlaces) routes(mux *http.ServeMux) {
	rider := func(h http.HandlerFunc) http.HandlerFunc { return s.signer.Require(auth.Rider, h) }
	mux.HandleFunc("GET /saved-places", rider(s.list))
	mux.HandleFunc("POST /saved-places", rider(s.create))
	mux.HandleFunc("PATCH /saved-places/{id}", rider(s.update))
	mux.HandleFunc("DELETE /saved-places/{id}", rider(s.delete))
}

func (s *savedPlaces) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), `SELECT id, label, address, lat, lng FROM saved_places
		WHERE rider_id=$1 ORDER BY created_at, id`, auth.From(r.Context()).UserID)
	if err != nil {
		fail(w, "list saved places", err)
		return
	}
	places, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (savedPlace, error) {
		var place savedPlace
		err := row.Scan(&place.ID, &place.Label, &place.Address, &place.Lat, &place.Lng)
		return place, err
	})
	if err != nil {
		fail(w, "list saved places", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"places": places})
}

type savedPlaceInput struct {
	Label   string   `json:"label"`
	Address string   `json:"address"`
	Lat     *float64 `json:"lat"`
	Lng     *float64 `json:"lng"`
}

func (input savedPlaceInput) normalized() (savedPlace, string, bool) {
	place := savedPlace{Label: strings.TrimSpace(input.Label), Address: strings.TrimSpace(input.Address)}
	if strings.EqualFold(place.Label, "home") {
		place.Label = "Home"
	} else if strings.EqualFold(place.Label, "work") {
		place.Label = "Work"
	}
	switch {
	case place.Label == "" || utf8.RuneCountInString(place.Label) > 30:
		return savedPlace{}, "invalid_label", false
	case place.Address == "":
		return savedPlace{}, "invalid_address", false
	case input.Lat == nil || input.Lng == nil || *input.Lat < -90 || *input.Lat > 90 || *input.Lng < -180 || *input.Lng > 180:
		return savedPlace{}, "invalid_coordinates", false
	}
	place.Lat, place.Lng = *input.Lat, *input.Lng
	return place, "", true
}

func (s *savedPlaces) create(w http.ResponseWriter, r *http.Request) {
	var input savedPlaceInput
	if !httpx.Decode(w, r, &input) {
		return
	}
	place, problem, ok := input.normalized()
	if !ok {
		httpx.Error(w, http.StatusBadRequest, problem)
		return
	}
	ctx, riderID := r.Context(), auth.From(r.Context()).UserID
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Serialize each rider's creates so concurrent requests cannot pass the cap together.
		if _, err := tx.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, riderID); err != nil {
			return err
		}
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM saved_places WHERE rider_id=$1`, riderID).Scan(&count); err != nil {
			return err
		}
		if count >= maxSavedPlaces {
			return errSavedPlacesLimit
		}
		return tx.QueryRow(ctx, `INSERT INTO saved_places (rider_id, label, address, lat, lng)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`, riderID, place.Label, place.Address, place.Lat, place.Lng).Scan(&place.ID)
	})
	if errors.Is(err, errSavedPlacesLimit) {
		httpx.Error(w, http.StatusConflict, "saved_places_limit")
		return
	}
	if writePlaceConflict(w, err, place.Label) {
		return
	}
	if err != nil {
		fail(w, "create saved place", err)
		return
	}
	httpx.JSON(w, http.StatusCreated, place)
}

var errSavedPlacesLimit = errors.New("saved places limit reached")

func (s *savedPlaces) update(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validID(id) {
		httpx.Error(w, http.StatusNotFound, "saved_place_not_found")
		return
	}
	var input savedPlaceInput
	if !httpx.Decode(w, r, &input) {
		return
	}
	place, problem, ok := input.normalized()
	if !ok {
		httpx.Error(w, http.StatusBadRequest, problem)
		return
	}
	place.ID = id
	err := s.db.QueryRow(r.Context(), `UPDATE saved_places SET label=$1, address=$2, lat=$3, lng=$4
		WHERE id=$5 AND rider_id=$6 RETURNING id`, place.Label, place.Address, place.Lat, place.Lng, id,
		auth.From(r.Context()).UserID).Scan(&place.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Error(w, http.StatusNotFound, "saved_place_not_found")
		return
	}
	if writePlaceConflict(w, err, place.Label) {
		return
	}
	if err != nil {
		fail(w, "update saved place", err)
		return
	}
	httpx.JSON(w, http.StatusOK, place)
}

func (s *savedPlaces) delete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !validID(id) {
		httpx.Error(w, http.StatusNotFound, "saved_place_not_found")
		return
	}
	tag, err := s.db.Exec(r.Context(), `DELETE FROM saved_places WHERE id=$1 AND rider_id=$2`, id, auth.From(r.Context()).UserID)
	if err != nil {
		fail(w, "delete saved place", err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Error(w, http.StatusNotFound, "saved_place_not_found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writePlaceConflict(w http.ResponseWriter, err error, label string) bool {
	var pgError *pgconn.PgError
	if !errors.As(err, &pgError) || pgError.Code != "23505" {
		return false
	}
	code := "saved_place_conflict"
	if strings.EqualFold(label, "Home") {
		code = "home_already_exists"
	} else if strings.EqualFold(label, "Work") {
		code = "work_already_exists"
	}
	httpx.Error(w, http.StatusConflict, code)
	return true
}
