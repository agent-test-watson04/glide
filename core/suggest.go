package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"glide/dispatch/city"
	"glide/internal/auth"
	"glide/internal/httpx"
)

const (
	maxSuggestions = 4
	samePlace      = 60  // metres: rides this close together went to the same place
	alreadyThere   = 150 // metres: never suggest where the rider is standing
	// A place is only "popular" once this many different riders went there, so that no
	// one person's destinations are shown to others.
	popularRiders = 3
)

type visit struct {
	Place string    `json:"place"`
	At    time.Time `json:"at"`
}

// rankFunc orders place keys by how likely the rider is to go there now.
type rankFunc func(ctx context.Context, visits []visit, popular map[string]float64) ([]string, error)

func mlRanker(baseURL string) rankFunc {
	client := &http.Client{Timeout: time.Second}
	return func(ctx context.Context, visits []visit, popular map[string]float64) ([]string, error) {
		body, err := json.Marshal(map[string]any{"visits": visits, "popular": popular})
		if err != nil {
			return nil, err
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/suggest", bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := client.Do(request)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return nil, errors.New("ml: " + response.Status)
		}
		var reply struct {
			Places []string `json:"places"`
		}
		return reply.Places, json.NewDecoder(response.Body).Decode(&reply)
	}
}

type suggestion struct {
	point
	Source string `json:"source"` // "history" or "popular"
}

// Shown until enough riders have made places popular for real.
var wellKnown = []string{"Panagal Park", "Nalli", "Mambalam", "Challa Mall", "Saravana Stores Super Market"}

type suggester struct {
	db     *pgxpool.Pool
	places []city.Place
	rank   rankFunc // nil when there is no ml service
}

func (s *suggester) known(name string, at city.Point) (city.Place, bool) {
	for _, p := range s.places {
		if p.Name == name && city.Metres(p.Point, at) < samePlace {
			return p, true
		}
	}
	return city.Place{}, false
}

// popular returns public places with their share of visits, most visited first.
func (s *suggester) popular(ctx context.Context) ([]point, []float64, error) {
	rows, err := s.db.Query(ctx, `SELECT q.dropoff_name, avg(q.dropoff_lat), avg(q.dropoff_lon), count(*)
		FROM trips t JOIN quotes q ON q.id=t.quote_id WHERE t.status='completed'
		GROUP BY q.dropoff_name HAVING count(DISTINCT t.rider_id) >= $1 ORDER BY count(*) DESC LIMIT 100`, popularRiders)
	if err != nil {
		return nil, nil, err
	}
	var places []point
	var visits []float64
	var name string
	var lat, lon float64
	var count int
	_, err = pgx.ForEachRow(rows, []any{&name, &lat, &lon, &count}, func() error {
		// Names come from riders' browsers; only ones on our own map are shown to others.
		if p, ok := s.known(name, city.Point{Lat: lat, Lon: lon}); ok && len(places) < 10 {
			places = append(places, point{p.Lat, p.Lon, p.Name})
			visits = append(visits, float64(count))
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	for _, name := range wellKnown {
		if i := slices.IndexFunc(s.places, func(p city.Place) bool { return p.Name == name }); i >= 0 && len(places) < 10 &&
			!slices.ContainsFunc(places, func(p point) bool { return p.Name == name }) {
			places = append(places, point{s.places[i].Lat, s.places[i].Lon, name})
			visits = append(visits, 0.5)
		}
	}
	total := 0.0
	for _, v := range visits {
		total += v
	}
	for i := range visits {
		visits[i] /= total
	}
	return places, visits, nil
}

func (s *suggester) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var here *city.Point
	if text := r.URL.Query().Get("from"); text != "" {
		lat, lon, found := strings.Cut(text, ",")
		a, errA := strconv.ParseFloat(lat, 64)
		b, errB := strconv.ParseFloat(lon, 64)
		if !found || errA != nil || errB != nil || !validPoint(point{Lat: a, Lon: b}) {
			httpx.Error(w, http.StatusBadRequest, "invalid_coordinates")
			return
		}
		here = &city.Point{Lat: a, Lon: b}
	}

	popular, shares, err := s.popular(ctx)
	if err != nil {
		fail(w, "popular places", err)
		return
	}
	// Each distinct place gets a key; the popular ones first.
	places := slices.Clone(popular)
	share := map[string]float64{}
	for i := range popular {
		share[strconv.Itoa(i)] = shares[i]
	}
	// Only this rider's own history, newest first.
	rows, err := s.db.Query(ctx, `SELECT q.dropoff_name, q.dropoff_lat, q.dropoff_lon, t.created_at
		FROM trips t JOIN quotes q ON q.id=t.quote_id WHERE t.rider_id=$1 AND t.status='completed'
		ORDER BY t.created_at DESC LIMIT 200`, auth.From(ctx).UserID)
	if err != nil {
		fail(w, "history", err)
		return
	}
	visits := []visit{}
	mine := map[string]bool{}
	var p point
	var at time.Time
	_, err = pgx.ForEachRow(rows, []any{&p.Name, &p.Lat, &p.Lon, &at}, func() error {
		i := slices.IndexFunc(places, func(q point) bool {
			return city.Metres(city.Point{Lat: p.Lat, Lon: p.Lon}, city.Point{Lat: q.Lat, Lon: q.Lon}) < samePlace
		})
		if i < 0 {
			i = len(places)
			places = append(places, p)
		}
		key := strconv.Itoa(i)
		mine[key] = true
		visits = append(visits, visit{key, at.UTC()})
		return nil
	})
	if err != nil {
		fail(w, "history", err)
		return
	}

	// Without the model, fall back to popular places.
	order := make([]string, len(popular))
	for i := range order {
		order[i] = strconv.Itoa(i)
	}
	if s.rank != nil {
		if ranked, err := s.rank(ctx, visits, share); err == nil {
			order = ranked
		} else if ctx.Err() == nil {
			log.Printf("suggestions unavailable, showing popular places: %v", err)
		}
	}

	result := []suggestion{}
	for _, key := range order {
		i, err := strconv.Atoi(key)
		if err != nil || i < 0 || i >= len(places) || len(result) == maxSuggestions {
			continue
		}
		p := places[i]
		if here != nil && city.Metres(*here, city.Point{Lat: p.Lat, Lon: p.Lon}) < alreadyThere {
			continue
		}
		if p.Name == "" {
			p.Name = "Pinned location"
		}
		source := "popular"
		if mine[key] {
			source = "history"
		}
		result = append(result, suggestion{p, source})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"suggestions": result})
}
