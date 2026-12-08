package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"

	"glide/internal/auth"
	"glide/internal/httpx"
)

type demandCell struct {
	South    float64 `json:"south"`
	West     float64 `json:"west"`
	North    float64 `json:"north"`
	East     float64 `json:"east"`
	Expected float64 `json:"expected"` // requests in the next 15 minutes
}

type pickup struct {
	Lat        float64 `json:"lat"`
	Lon        float64 `json:"lon"`
	MinutesAgo float64 `json:"minutesAgo"`
}

// demand asks the model for a forecast, from the last hour of real requests.
type demand struct {
	recent func(ctx context.Context) ([]pickup, error)
	url    string // empty without an ml service
	every  time.Duration

	mu    sync.Mutex
	cells []demandCell
	at    time.Time
}

// forecast is shared by every caller and refreshed at most once per `every`.
func (d *demand) forecast(ctx context.Context) ([]demandCell, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.cells != nil && time.Since(d.at) < d.every {
		return d.cells, nil
	}
	if d.url == "" {
		return nil, errors.New("no ml service")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	pickups, err := d.recent(ctx)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{"requests": pickups})
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, d.url+"/demand", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errors.New("ml: " + response.Status)
	}
	var reply struct {
		Cells []demandCell `json:"cells"`
	}
	if err := json.NewDecoder(response.Body).Decode(&reply); err != nil {
		return nil, err
	}
	d.cells, d.at = reply.Cells, time.Now()
	return d.cells, nil
}

func (d *demand) routes(mux *http.ServeMux, signer *auth.Signer) {
	mux.HandleFunc("GET /demand", signer.Require(auth.Driver, func(w http.ResponseWriter, r *http.Request) {
		cells, err := d.forecast(r.Context())
		if err != nil {
			log.Printf("demand: %v", err)
			httpx.Error(w, http.StatusServiceUnavailable, "demand_unavailable")
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"minutes": 15, "cells": cells})
	}))
}

// recentPickups reads the last hour of requests from core.
func (c *coreClient) recentPickups(ctx context.Context) ([]pickup, error) {
	response, err := c.do(ctx, http.MethodGet, "/internal/recent-pickups", nil)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errors.New("core: " + response.Status)
	}
	var reply struct {
		Pickups []pickup `json:"pickups"`
	}
	return reply.Pickups, json.NewDecoder(response.Body).Decode(&reply)
}
