package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"time"
)

// A surge never goes below the normal price or above double.
const (
	noSurge  = 100
	maxSurge = 200
)

// surgeFunc says how busy the pickup is, as a percentage of the normal price.
type surgeFunc func(ctx context.Context, pickup point) (percent int, err error)

// dispatchSurge asks dispatch, which knows the forecast and where free drivers are.
func dispatchSurge(baseURL, token string) surgeFunc {
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	return func(ctx context.Context, pickup point) (int, error) {
		query := url.Values{"at": {fmt.Sprintf("%f,%f", pickup.Lat, pickup.Lon)}}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/internal/surge?"+query.Encode(), nil)
		if err != nil {
			return 0, err
		}
		request.Header.Set("X-Internal-Token", token)
		response, err := client.Do(request)
		if err != nil {
			return 0, err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return 0, errors.New("dispatch: " + response.Status)
		}
		var body struct {
			Percent int `json:"percent"`
		}
		return body.Percent, json.NewDecoder(response.Body).Decode(&body)
	}
}

// surgeAt is always usable: if the surge cannot be worked out, the price is the normal one.
func surgeAt(ctx context.Context, surge surgeFunc, pickup point) int {
	if surge == nil {
		return noSurge
	}
	percent, err := surge(ctx, pickup)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("surge unavailable, charging the normal price: %v", err)
		}
		return noSurge
	}
	return min(max(percent, noSurge), maxSurge)
}
