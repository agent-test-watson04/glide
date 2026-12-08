package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"glide/dispatch/city"
)

func TestRouteEndpoint(t *testing.T) {
	roads, err := city.Load()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mapRoutes(mux, roads, nil)
	a, b := roads.Places[0], roads.Places[len(roads.Places)-1]
	valid := fmt.Sprintf("from=%f,%f&to=%f,%f", a.Lat, a.Lon, b.Lat, b.Lon)
	for query, want := range map[string]int{
		valid:                  http.StatusOK,
		"from=abc&to=1,2":      http.StatusBadRequest,
		"from=NaN,NaN&to=1,2":  http.StatusBadRequest,
		"from=200,80&to=13,80": http.StatusBadRequest,
		"from=0,0&to=0,0":      http.StatusUnprocessableEntity,
	} {
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/route?"+query, nil))
		if recorder.Code != want {
			t.Errorf("%s: got %d, want %d: %s", query, recorder.Code, want, recorder.Body)
		}
	}
}
