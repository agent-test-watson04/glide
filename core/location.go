package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// atFunc reports whether a driver's live position is at the given point.
type atFunc func(ctx context.Context, driverID string, place point) (bool, error)

// dispatchAPI is everything core asks of dispatch.
type dispatchAPI struct {
	route    routeFunc
	surge    surgeFunc
	driverAt atFunc
}

func dispatchDriverAt(baseURL, token string) atFunc {
	client := &http.Client{Timeout: 2 * time.Second}
	return func(ctx context.Context, driverID string, place point) (bool, error) {
		query := url.Values{"at": {fmt.Sprintf("%f,%f", place.Lat, place.Lon)}}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet,
			baseURL+"/internal/drivers/"+url.PathEscape(driverID)+"/at?"+query.Encode(), nil)
		if err != nil {
			return false, err
		}
		request.Header.Set("X-Internal-Token", token)
		response, err := client.Do(request)
		if err != nil {
			return false, err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return false, errors.New("dispatch: " + response.Status)
		}
		var body struct {
			There bool `json:"there"`
		}
		return body.There, json.NewDecoder(response.Body).Decode(&body)
	}
}
