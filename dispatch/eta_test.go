package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPredictorFallsBack(t *testing.T) {
	legs := []leg{{RouteSeconds: 100}, {RouteSeconds: 200}}
	router := []float64{100, 200}
	var reply func(http.ResponseWriter)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"routeSeconds":100`) || !strings.Contains(string(body), `"from":{`) {
			t.Errorf("request: %s", body)
		}
		reply(w)
	}))
	defer server.Close()
	text := func(s string) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) { _, _ = w.Write([]byte(s)) }
	}
	p := newPredictor(server.URL)

	reply = text(`{"etaSeconds":[150,260]}`)
	if got := p.seconds(context.Background(), legs...); !slices.Equal(got, []float64{150, 260}) {
		t.Fatalf("model: %v", got)
	}
	for name, broken := range map[string]func(http.ResponseWriter){
		"untrained":   func(w http.ResponseWriter) { w.WriteHeader(503) },
		"short reply": text(`{"etaSeconds":[150]}`),
		"garbage":     text(`oops`),
		"slow":        func(http.ResponseWriter) { time.Sleep(700 * time.Millisecond) },
	} {
		reply = broken
		if got := p.seconds(context.Background(), legs...); !slices.Equal(got, router) {
			t.Errorf("%s: %v", name, got)
		}
	}
	var none *predictor
	if got := none.seconds(context.Background(), legs...); !slices.Equal(got, router) {
		t.Errorf("no model: %v", got)
	}
}
