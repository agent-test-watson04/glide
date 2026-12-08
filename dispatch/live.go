package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"

	"glide/dispatch/city"
	"glide/internal/auth"
	"glide/internal/httpx"
)

// trip reads a trip as the caller: core decides whether they may see it.
func (c *coreClient) trip(ctx context.Context, id string, session *http.Cookie) (int, json.RawMessage, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/trips/"+url.PathEscape(id), nil)
	if err != nil {
		return 0, nil, err
	}
	request.AddCookie(session)
	response, err := c.http.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	return response.StatusCode, body, err
}

type tripReader interface {
	trip(ctx context.Context, id string, session *http.Cookie) (int, json.RawMessage, error)
}

// live streams a trip's state and the car's position as server-sent events.
type live struct {
	core   tripReader
	roads  *city.Map
	eta    *predictor
	locate func(ctx context.Context, driver string) (city.Point, bool, error)
	every  time.Duration
}

type update struct {
	Trip       json.RawMessage `json:"trip"`
	Driver     *city.Point     `json:"driver,omitempty"`
	ETASeconds *float64        `json:"etaSeconds,omitempty"`
	Path       []city.Point    `json:"path,omitempty"`
}

type tripState struct {
	Status   string     `json:"status"`
	DriverID string     `json:"driverId"`
	Pickup   city.Point `json:"pickup"`
	Dropoff  city.Point `json:"dropoff"`
}

func (l *live) routes(mux *http.ServeMux, signer *auth.Signer) {
	mux.HandleFunc("GET /trips/{id}/live", signer.Require("", l.stream))
}

func (l *live) stream(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), r.PathValue("id")
	session, err := r.Cookie(auth.Cookie)
	if err != nil {
		httpx.Error(w, http.StatusUnauthorized, "not_signed_in")
		return
	}
	status, body, err := l.core.trip(ctx, id, session)
	if err != nil || status >= 500 {
		httpx.Error(w, http.StatusServiceUnavailable, "trip_unavailable")
		return
	}
	if status != http.StatusOK {
		httpx.Error(w, status, "trip_not_found")
		return
	}
	// no-transform stops the web server compressing, and so holding back, the stream.
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	flusher := http.NewResponseController(w)
	for {
		next, state, err := l.snapshot(ctx, body)
		if err != nil {
			log.Printf("live %s: %v", id, err)
			return // the browser reconnects
		}
		data, err := json.Marshal(next)
		if err != nil {
			return
		}
		if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil || flusher.Flush() != nil {
			return
		}
		switch state.Status {
		case "completed", "cancelled", "no_drivers":
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(l.every):
		}
		status, body, err = l.core.trip(ctx, id, session)
		if err != nil || status != http.StatusOK {
			return
		}
	}
}

// snapshot adds the car's position, and the road still ahead of it, to the trip.
func (l *live) snapshot(ctx context.Context, body json.RawMessage) (update, tripState, error) {
	var state tripState
	next := update{Trip: body}
	if err := json.Unmarshal(body, &state); err != nil {
		return next, state, err
	}
	var target *city.Point
	switch state.Status {
	case "accepted":
		target = &state.Pickup
	case "in_progress":
		target = &state.Dropoff
	case "arriving":
	default:
		return next, state, nil
	}
	at, online, err := l.locate(ctx, state.DriverID)
	if err != nil || !online {
		return next, state, err
	}
	next.Driver = &at
	if target != nil {
		if route, err := l.roads.Route(at, *target); err == nil {
			seconds := l.eta.seconds(ctx, legFor(at, *target, route))[0]
			next.ETASeconds, next.Path = &seconds, route.Path
		}
	}
	return next, state, nil
}
