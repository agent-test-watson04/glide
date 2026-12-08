package main

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"glide/dispatch/city"
	"glide/internal/auth"
)

func TestSuggestions(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	roads, err := city.Load()
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := auth.NewSigner(strings.Repeat("s", 32))
	var asked []visit
	var broken bool
	// A stand-in model: places the rider visited, newest first, then the rest.
	s := &suggester{db: db, places: roads.Places, rank: func(_ context.Context, visits []visit, popular map[string]float64) ([]string, error) {
		if broken {
			return nil, errors.New("down")
		}
		asked = visits
		var order []string
		for _, v := range visits {
			if !slices.Contains(order, v.Place) {
				order = append(order, v.Place)
			}
		}
		for _, key := range slices.SortedFunc(maps.Keys(popular), func(a, b string) int { return cmp.Compare(popular[b], popular[a]) }) {
			if !slices.Contains(order, key) {
				order = append(order, key)
			}
		}
		return order, nil
	}}
	newUser := func() string {
		var id string
		if err := db.QueryRow(ctx, `INSERT INTO users (email, password_hash, name, role) VALUES ($1,'x','T','rider') RETURNING id`,
			"sg"+unique()+"@example.test").Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	rode := func(rider, name string, lat, lon float64) {
		_, err := db.Exec(ctx, `WITH q AS (INSERT INTO quotes (rider_id, pickup_lat, pickup_lon, dropoff_lat, dropoff_lon, dropoff_name,
			distance_m, duration_s, fare, expires_at) VALUES ($1,13,80,$2,$3,$4,1,1,1,now()) RETURNING id)
			INSERT INTO trips (quote_id, rider_id, status) SELECT id, $1, 'completed' FROM q`, rider, lat, lon, name)
		if err != nil {
			t.Fatal(err)
		}
	}
	get := func(rider, query string) []string {
		token, _ := signer.Sign(auth.Session{UserID: rider, Role: auth.Rider, Expires: time.Now().Add(time.Hour).Unix()})
		request := httptest.NewRequest("GET", "/suggestions"+query, nil)
		request.AddCookie(&http.Cookie{Name: auth.Cookie, Value: token})
		recorder := httptest.NewRecorder()
		signer.Require(auth.Rider, s.list)(recorder, request)
		if recorder.Code != 200 {
			t.Fatalf("%d %s", recorder.Code, recorder.Body)
		}
		var names []string
		for _, part := range strings.Split(recorder.Body.String(), `"name":"`)[1:] {
			name, rest, _ := strings.Cut(part, `"`)
			source, _, _ := strings.Cut(strings.TrimPrefix(rest, `,"source":"`), `"`)
			names = append(names, source+":"+name)
		}
		return names
	}

	me := newUser()
	before := get(me, "")
	if len(before) != maxSuggestions || !strings.HasPrefix(before[0], "popular:") {
		t.Fatalf("new rider: %v", before)
	}

	// One neighbour's private pin and one made-up name must never reach me.
	neighbour := newUser()
	rode(neighbour, "My home, flat 4B", 13.0301, 80.2301)
	for range popularRiders {
		rode(newUser(), "Not a real place", 13.0302, 80.2302)
	}
	// Enough different riders make a real place popular.
	park := roads.Places[slices.IndexFunc(roads.Places, func(p city.Place) bool { return p.Name == "Globus" })]
	for range popularRiders + 5 {
		rode(newUser(), park.Name, park.Lat, park.Lon)
	}
	now := get(me, "")
	if now[0] != "popular:Globus" || strings.Contains(strings.Join(now, " "), "flat 4B") || strings.Contains(strings.Join(now, " "), "Not a real") {
		t.Fatalf("popular: %v", now)
	}

	rode(me, "Gym", 13.0450, 80.2400)
	rode(me, "Gym", 13.04501, 80.24001) // the same place again, a metre away
	mine := get(me, "")
	if mine[0] != "history:Gym" || len(asked) != 2 || asked[0].Place != asked[1].Place {
		t.Fatalf("history: %v %v", mine, asked)
	}
	if there := get(me, "?from=13.0450,80.2400"); strings.Contains(strings.Join(there, " "), "Gym") {
		t.Fatalf("suggested where I am: %v", there)
	}
	if other := get(neighbour, ""); strings.Contains(strings.Join(other, " "), "Gym") {
		t.Fatalf("another rider sees my places: %v", other)
	}
	broken = true
	if down := get(me, ""); down[0] != "popular:Globus" {
		t.Fatalf("without ml: %v", down)
	}
}
