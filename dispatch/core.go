package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"glide/dispatch/city"
)

type openTrip struct {
	ID           string     `json:"id"`
	Status       string     `json:"status"`
	Pickup       city.Point `json:"pickup"`
	DriverID     string     `json:"driverId"`
	OfferExpired bool       `json:"offerExpired"`
	AgeSeconds   float64    `json:"ageSeconds"`
	Tried        []string   `json:"tried"`
}

type activeTrip struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	DriverID string `json:"driverId"`
}

type openWork struct {
	Trips       []openTrip   `json:"trips"`
	BusyDrivers []string     `json:"busyDrivers"`
	Active      []activeTrip `json:"active"`
}

// coreAPI is what matching needs from core, which owns every trip.
type coreAPI interface {
	open(ctx context.Context) (openWork, error)
	// act performs offer, expire, no-drivers, release or abandon. errDriverBusy means try someone else.
	act(ctx context.Context, trip, action, driver string) error
}

var errDriverBusy = errors.New("driver_busy")

type coreClient struct {
	base, token string
	http        *http.Client
}

func newCoreClient(base, token string) *coreClient {
	return &coreClient{base, token, &http.Client{Timeout: 3 * time.Second}}
}

func (c *coreClient) do(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("X-Internal-Token", c.token)
	request.Header.Set("Content-Type", "application/json")
	return c.http.Do(request)
}

func (c *coreClient) open(ctx context.Context) (openWork, error) {
	var work openWork
	response, err := c.do(ctx, http.MethodGet, "/internal/open-trips", nil)
	if err != nil {
		return work, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return work, errors.New("core: " + response.Status)
	}
	return work, json.NewDecoder(response.Body).Decode(&work)
}

func (c *coreClient) act(ctx context.Context, trip, action, driver string) error {
	var body []byte
	if driver != "" {
		body, _ = json.Marshal(map[string]string{"driverId": driver})
	}
	response, err := c.do(ctx, http.MethodPost, "/internal/trips/"+trip+"/"+action, body)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusOK {
		return nil
	}
	var problem struct {
		Error string `json:"error"`
	}
	_ = json.NewDecoder(response.Body).Decode(&problem)
	if problem.Error == errDriverBusy.Error() {
		return errDriverBusy
	}
	return errors.New(action + ": " + response.Status + " " + problem.Error)
}
