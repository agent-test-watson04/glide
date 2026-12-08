package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"glide/dispatch/city"
	"glide/internal/auth"
)

type fakeTrips []string // one status per read

func (f *fakeTrips) trip(_ context.Context, id string, _ *http.Cookie) (int, json.RawMessage, error) {
	if id != "mine" {
		return http.StatusNotFound, nil, nil
	}
	status := (*f)[0]
	if len(*f) > 1 {
		*f = (*f)[1:]
	}
	return 200, json.RawMessage(fmt.Sprintf(`{"status":%q,"driverId":"d","pickup":{"lat":13.0474821,"lon":80.2450469},"dropoff":{"lat":13.0445389,"lon":80.221183}}`, status)), nil
}

func TestLiveStream(t *testing.T) {
	roads, err := city.Load()
	if err != nil {
		t.Fatal(err)
	}
	signer, _ := auth.NewSigner(strings.Repeat("l", 32))
	token, _ := signer.Sign(auth.Session{UserID: "r", Role: auth.Rider, Expires: time.Now().Add(time.Hour).Unix()})
	trips := &fakeTrips{"requested", "accepted", "completed"}
	mux := http.NewServeMux()
	(&live{core: trips, roads: roads, every: time.Millisecond, locate: func(context.Context, string) (city.Point, bool, error) {
		return roads.Places[3].Point, true, nil
	}}).routes(mux, signer)
	server := httptest.NewServer(mux)
	defer server.Close()
	get := func(path, cookie string) (int, string) {
		request, _ := http.NewRequest("GET", server.URL+path, nil)
		if cookie != "" {
			request.AddCookie(&http.Cookie{Name: auth.Cookie, Value: cookie})
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(body)
	}

	if status, _ := get("/trips/mine/live", ""); status != 401 {
		t.Fatalf("signed out: %d", status)
	}
	if status, _ := get("/trips/theirs/live", token); status != 404 {
		t.Fatalf("someone else's trip: %d", status)
	}
	_, body := get("/trips/mine/live", token) // ends by itself once completed
	events := strings.Split(strings.TrimSpace(body), "\n\n")
	if len(events) != 3 || strings.Contains(events[0], `"driver":`) || !strings.Contains(events[1], `"etaSeconds"`) || !strings.Contains(events[1], `"path"`) {
		t.Fatalf("events: %v", events)
	}
}
