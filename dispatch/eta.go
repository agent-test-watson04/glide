package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync/atomic"
	"time"

	"glide/dispatch/city"
)

type leg struct {
	From           city.Point `json:"from"`
	To             city.Point `json:"to"`
	DistanceMeters float64    `json:"distanceMeters"`
	RouteSeconds   float64    `json:"routeSeconds"`
}

func legFor(from, to city.Point, r city.Route) leg {
	return leg{from, to, r.DistanceMeters, r.DurationSeconds}
}

// predictor asks the ml service for realistic travel times. It is optional: without it,
// or when it is slow or down, the router's own estimate is used. A nil predictor does that.
type predictor struct {
	url     string
	http    *http.Client
	failing atomic.Bool
}

func newPredictor(baseURL string) *predictor {
	return &predictor{url: baseURL + "/eta", http: &http.Client{Timeout: 500 * time.Millisecond}}
}

// seconds returns one travel time per leg, always.
func (p *predictor) seconds(ctx context.Context, legs ...leg) []float64 {
	result := make([]float64, len(legs))
	for i, l := range legs {
		result[i] = l.RouteSeconds
	}
	if p == nil || len(legs) == 0 {
		return result
	}
	predicted, err := p.ask(ctx, legs)
	if err != nil {
		if ctx.Err() == nil && !p.failing.Swap(true) {
			log.Printf("eta model unavailable, using router times: %v", err)
		}
		return result
	}
	if p.failing.Swap(false) {
		log.Print("eta model is back")
	}
	return predicted
}

func (p *predictor) ask(ctx context.Context, legs []leg) ([]float64, error) {
	body, err := json.Marshal(map[string]any{"trips": legs})
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := p.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errors.New(response.Status)
	}
	var reply struct {
		ETASeconds []float64 `json:"etaSeconds"`
	}
	if err := json.NewDecoder(response.Body).Decode(&reply); err != nil {
		return nil, err
	}
	if len(reply.ETASeconds) != len(legs) {
		return nil, errors.New("wrong number of predictions")
	}
	return reply.ETASeconds, nil
}
