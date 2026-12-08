package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"time"
)

type point struct {
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
	Name string  `json:"name,omitempty"`
}

// routeFunc returns the road distance and driving time between two points.
type routeFunc func(ctx context.Context, from, to point) (meters, seconds int, err error)

// routeError is a request problem dispatch reported, such as a point off the map.
type routeError struct{ code string }

func (e routeError) Error() string { return e.code }

// dispatchRouter asks the dispatch service for routes.
func dispatchRouter(baseURL string) routeFunc {
	client := &http.Client{Timeout: 3 * time.Second}
	return func(ctx context.Context, from, to point) (int, int, error) {
		query := url.Values{
			"from": {fmt.Sprintf("%f,%f", from.Lat, from.Lon)},
			"to":   {fmt.Sprintf("%f,%f", to.Lat, to.Lon)},
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/route?"+query.Encode(), nil)
		if err != nil {
			return 0, 0, err
		}
		response, err := client.Do(request)
		if err != nil {
			return 0, 0, err
		}
		defer response.Body.Close()
		var body struct {
			DistanceMeters  float64 `json:"distanceMeters"`
			DurationSeconds float64 `json:"durationSeconds"`
			Error           string  `json:"error"`
		}
		if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
			return 0, 0, err
		}
		if response.StatusCode == http.StatusUnprocessableEntity {
			return 0, 0, routeError{body.Error}
		}
		if response.StatusCode != http.StatusOK {
			return 0, 0, errors.New("dispatch: " + response.Status)
		}
		return int(math.Round(body.DistanceMeters)), int(math.Round(body.DurationSeconds)), nil
	}
}
