// Package driver imitates a driver's phone using the same public API a real one would.
package driver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"time"

	"glide/dispatch/city"
	"glide/sim/traffic"
)

// Client is a signed-in user of the APIs.
type Client struct {
	Core, Dispatch string
	http           *http.Client
}

func NewClient(core, dispatch string) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{core, dispatch, &http.Client{Jar: jar, Timeout: 10 * time.Second}}
}

// Call sends body as JSON and decodes a successful reply into result.
func (c *Client) Call(ctx context.Context, method, url string, body, result any) (int, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return 0, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		return response.StatusCode, fmt.Errorf("%s %s: %s", method, url, response.Status)
	}
	if result != nil && response.StatusCode != http.StatusNoContent {
		return response.StatusCode, json.NewDecoder(response.Body).Decode(result)
	}
	return response.StatusCode, nil
}

// SignUp creates the account, or signs in when it already exists. It returns the user's id.
func (c *Client) SignUp(ctx context.Context, account map[string]any) (string, error) {
	var user struct {
		ID string `json:"id"`
	}
	status, err := c.Call(ctx, http.MethodPost, c.Core+"/auth/register", account, &user)
	if status == http.StatusConflict {
		_, err = c.Call(ctx, http.MethodPost, c.Core+"/auth/login",
			map[string]any{"email": account["email"], "password": account["password"]}, &user)
	}
	return user.ID, err
}

// Driver is one simulated driver.
type Driver struct {
	*Client
	At      city.Point
	Speedup float64       // times faster than real driving
	Tick    time.Duration // how often to report and check for work
	Decline float64       // share of offers refused
	Ignore  int           // offers to leave unanswered first

	ignored string
	leg     string       // trip id and status the path belongs to
	path    []city.Point // what is left to drive
	speed   float64      // metres per second
}

type trip struct {
	ID      string     `json:"id"`
	Status  string     `json:"status"`
	Pickup  city.Point `json:"pickup"`
	Dropoff city.Point `json:"dropoff"`
}

// Run reports the position and works through offered trips until ctx ends.
func (d *Driver) Run(ctx context.Context, logf func(string, ...any)) {
	ticker := time.NewTicker(d.Tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if err := d.step(ctx); err != nil && ctx.Err() == nil {
			logf("driver: %v", err)
		}
	}
}

func (d *Driver) report(ctx context.Context) error {
	_, err := d.Call(ctx, http.MethodPost, d.Dispatch+"/drivers/location", d.At, nil)
	return err
}

func (d *Driver) step(ctx context.Context) error {
	if err := d.report(ctx); err != nil {
		return err
	}
	var mine struct {
		Trips []trip `json:"trips"`
	}
	if _, err := d.Call(ctx, http.MethodGet, d.Core+"/trips", nil, &mine); err != nil {
		return err
	}
	for _, t := range mine.Trips {
		act := func(action string) error {
			status, err := d.Call(ctx, http.MethodPost, d.Core+"/trips/"+t.ID+"/"+action, nil, nil)
			// The rider may cancel, or the offer lapse, while we act.
			if status == http.StatusConflict || status == http.StatusNotFound {
				return nil
			}
			return err
		}
		switch t.Status {
		case "offered":
			if t.ID == d.ignored {
				return nil
			}
			if d.Ignore > 0 {
				d.Ignore, d.ignored = d.Ignore-1, t.ID
				return nil
			}
			if rand.Float64() < d.Decline {
				return act("decline")
			}
			return act("accept")
		case "accepted":
			if d.drive(ctx, t, t.Pickup) {
				// core checks where we are, so report the new position first.
				if err := d.report(ctx); err != nil {
					return err
				}
				return act("arrive")
			}
			return nil
		case "arriving":
			return act("start")
		case "in_progress":
			if d.drive(ctx, t, t.Dropoff) {
				if err := d.report(ctx); err != nil {
					return err
				}
				return act("complete")
			}
			return nil
		}
	}
	return nil
}

// drive moves one tick along the road to target and reports whether it has arrived.
func (d *Driver) drive(ctx context.Context, t trip, target city.Point) bool {
	if leg := t.ID + t.Status; leg != d.leg {
		var route struct {
			DistanceMeters float64      `json:"distanceMeters"`
			RouteSeconds   float64      `json:"routeSeconds"`
			Path           []city.Point `json:"path"`
		}
		url := fmt.Sprintf("%s/route?from=%f,%f&to=%f,%f", d.Dispatch, d.At.Lat, d.At.Lon, target.Lat, target.Lon)
		if _, err := d.Call(ctx, http.MethodGet, url, nil, &route); err != nil {
			return false // try again next tick
		}
		d.leg, d.path, d.speed = leg, route.Path, 7
		// Simulated cars sit in the simulated traffic, which is what the ETA model learns.
		if route.RouteSeconds > 0 {
			d.speed = route.DistanceMeters / route.RouteSeconds / traffic.Factor(time.Now(), d.At, target)
		}
	}
	d.At, d.path = Advance(d.At, d.path, d.speed*d.Speedup*d.Tick.Seconds())
	return len(d.path) == 0
}

// Advance moves up to metres along path and returns the new position and the remaining path.
func Advance(at city.Point, path []city.Point, metres float64) (city.Point, []city.Point) {
	for len(path) > 0 {
		length := city.Metres(at, path[0])
		if length > metres {
			share := metres / length
			return city.Point{Lat: at.Lat + (path[0].Lat-at.Lat)*share, Lon: at.Lon + (path[0].Lon-at.Lon)*share}, path
		}
		metres -= length
		at, path = path[0], path[1:]
	}
	return at, nil
}
