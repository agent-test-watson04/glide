package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDemandForecastIsCached(t *testing.T) {
	asked := 0
	ml := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), `"minutesAgo":3`) {
			t.Errorf("request: %s", body)
		}
		_, _ = w.Write([]byte(`{"minutes":15,"cells":[{"south":13,"west":80,"north":13.1,"east":80.1,"expected":4.5}]}`))
	}))
	defer ml.Close()
	d := &demand{url: ml.URL, every: time.Minute, recent: func(context.Context) ([]pickup, error) {
		return []pickup{{13.05, 80.05, 3}}, nil
	}}
	for range 3 {
		cells, err := d.forecast(context.Background())
		if err != nil || len(cells) != 1 || cells[0].Expected != 4.5 {
			t.Fatalf("%v %v", cells, err)
		}
	}
	if asked != 1 {
		t.Fatalf("asked the model %d times", asked)
	}
	if _, err := (&demand{}).forecast(context.Background()); err == nil {
		t.Fatal("expected an error without ml")
	}
}
