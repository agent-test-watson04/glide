package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"glide/dispatch/city"
)

func TestSurgeRule(t *testing.T) {
	for _, c := range []struct {
		expected float64
		free     int
		want     int
	}{
		{0, 0, 100}, {2.9, 0, 100}, // quiet areas never surge, even with no drivers
		{8, 6, 100}, {8, 2, 120}, {8, 1, 150}, {29, 0, 200}, {29, 20, 100},
	} {
		if got := surgePercent(c.expected, c.free); got != c.want {
			t.Errorf("%v requests, %d drivers: %d, want %d", c.expected, c.free, got, c.want)
		}
	}
}

func TestSurgeCountsOnlyFreeDriversNearby(t *testing.T) {
	here := city.Point{Lat: 13.04, Lon: 80.23}
	at := func(id string, north float64) nearby {
		return nearby{id, city.Point{Lat: here.Lat + north, Lon: here.Lon}}
	}
	broken := false
	s := &surge{
		token: "secret",
		forecast: func(context.Context) ([]demandCell, error) {
			if broken {
				return nil, errors.New("down")
			}
			return []demandCell{{South: 13.03, West: 80.22, North: 13.05, East: 80.24, Expected: 8}}, nil
		},
		fleet: fakeFleet{at("free", 0.001), at("busy", 0.001), at("far", 0.015)},
		core:  &fakeCore{work: openWork{BusyDrivers: []string{"busy"}}},
	}
	mux := http.NewServeMux()
	s.routes(mux)
	get := func(token string) (int, string) {
		request := httptest.NewRequest("GET", "/internal/surge?at=13.04,80.23", nil)
		request.Header.Set("X-Internal-Token", token)
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, request)
		return recorder.Code, recorder.Body.String()
	}
	if code, _ := get(""); code != 401 {
		t.Fatalf("no token: %d", code)
	}
	if code, body := get("secret"); code != 200 || !strings.Contains(body, `"freeDrivers":1`) || !strings.Contains(body, `"percent":150`) {
		t.Fatalf("%d %s", code, body)
	}
	there := func(driver string) string {
		request := httptest.NewRequest("GET", "/internal/drivers/"+driver+"/at?at=13.04,80.23", nil)
		request.Header.Set("X-Internal-Token", "secret")
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, request)
		return strings.TrimSpace(recorder.Body.String())
	}
	for driver, want := range map[string]string{"free": `{"there":true}`, "far": `{"there":false}`, "offline": `{"there":false}`} {
		if got := there(driver); got != want {
			t.Errorf("%s: %s", driver, got)
		}
	}
	broken = true
	if code, _ := get("secret"); code != 503 {
		t.Fatalf("without a forecast: %d", code)
	}
}
