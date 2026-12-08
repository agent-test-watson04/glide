package main

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"glide/dispatch/city"
	"glide/internal/httpx"
)

// routeReply carries the predicted time as durationSeconds, and the router's own as routeSeconds.
type routeReply struct {
	city.Route
	RouteSeconds float64 `json:"routeSeconds"`
}

func mapRoutes(mux *http.ServeMux, roads *city.Map, eta *predictor) {
	mux.HandleFunc("GET /places", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]any{"places": roads.Places, "attribution": roads.Attribution})
	})
	segments := roads.Segments()
	mux.HandleFunc("GET /map", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]any{"segments": segments, "attribution": roads.Attribution})
	})
	mux.HandleFunc("GET /route", func(w http.ResponseWriter, r *http.Request) {
		from, okFrom := parsePoint(r.URL.Query().Get("from"))
		to, okTo := parsePoint(r.URL.Query().Get("to"))
		if !okFrom || !okTo {
			httpx.Error(w, http.StatusBadRequest, "invalid_coordinates")
			return
		}
		route, err := roads.Route(from, to)
		switch {
		case errors.Is(err, city.ErrOffMap):
			httpx.Error(w, http.StatusUnprocessableEntity, "outside_service_area")
		case errors.Is(err, city.ErrNoRoute):
			httpx.Error(w, http.StatusUnprocessableEntity, "no_route")
		case err != nil:
			httpx.Error(w, http.StatusInternalServerError, "route_failed")
		default:
			reply := routeReply{route, route.DurationSeconds}
			reply.DurationSeconds = eta.seconds(r.Context(), legFor(from, to, route))[0]
			httpx.JSON(w, http.StatusOK, reply)
		}
	})
}

// parsePoint reads "lat,lon".
func parsePoint(value string) (city.Point, bool) {
	latText, lonText, found := strings.Cut(value, ",")
	lat, errLat := strconv.ParseFloat(latText, 64)
	lon, errLon := strconv.ParseFloat(lonText, 64)
	ok := found && errLat == nil && errLon == nil && math.Abs(lat) <= 90 && math.Abs(lon) <= 180
	return city.Point{Lat: lat, Lon: lon}, ok
}
