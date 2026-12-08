package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
)

const testToken = "test-internal-token"

// fakeRoute stands in for dispatch: lat 0 is "off the map", lat 1 is "dispatch down".
func fakeRoute(_ context.Context, from, to point) (int, int, error) {
	switch {
	case from.Lat == 0:
		return 0, 0, routeError{"outside_service_area"}
	case from.Lat == 1:
		return 0, 0, context.DeadlineExceeded
	case from == to:
		return 0, 0, nil
	}
	return 2000, 360, nil
}

var (
	pickup  = map[string]any{"lat": 13.04, "lon": 80.23, "name": "Pondy Bazaar"}
	dropoff = map[string]any{"lat": 13.05, "lon": 80.24}
)

func signUp(t *testing.T, server *httptest.Server, role string) (client, string) {
	c := newClient(t, server)
	body := rider(role + unique() + "@example.test")
	if role == "driver" {
		body["role"], body["vehicle"] = "driver", map[string]any{"model": "Swift", "plate": "TN" + unique()}
	}
	status, user := c.call("POST", "/auth/register", body)
	if status != 201 {
		t.Fatalf("sign up: %d %v", status, user)
	}
	return c, user["id"].(string)
}

func quoteFor(t *testing.T, c client) string {
	status, quote := c.call("POST", "/quotes", map[string]any{"pickup": pickup, "dropoff": dropoff})
	if status != 201 {
		t.Fatalf("quote: %d %v", status, quote)
	}
	// 40 base + 2 km * 12 + 6 min * 1.5 = 73 rupees
	if quote["fare"] != float64(7300) {
		t.Fatalf("fare: %v", quote["fare"])
	}
	return quote["id"].(string)
}

func book(t *testing.T, c client) string {
	status, trip := c.call("POST", "/trips", map[string]any{"quoteId": quoteFor(t, c)})
	if status != 201 {
		t.Fatalf("book: %d %v", status, trip)
	}
	return trip["id"].(string)
}

// system calls an internal endpoint the way dispatch will.
func system(t *testing.T, server *httptest.Server, token, trip, action, driver string) int {
	body := ""
	if driver != "" {
		body = `{"driverId":"` + driver + `"}`
	}
	request, _ := http.NewRequest("POST", server.URL+"/internal/trips/"+trip+"/"+action, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Internal-Token", token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Error(err)
		return 0
	}
	response.Body.Close()
	return response.StatusCode
}

func expect(t *testing.T, step string, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %d, want %d", step, got, want)
	}
}

func do(c client, trip, action string) int {
	status, _ := c.call("POST", "/trips/"+trip+"/"+action, nil)
	return status
}

func TestFare(t *testing.T) {
	for _, c := range []struct{ meters, seconds, want int }{{100, 30, 6000}, {2000, 360, 7300}, {5230, 900, 12500}} {
		if got := fare(c.meters, c.seconds); got != c.want {
			t.Errorf("fare(%d,%d) = %d, want %d", c.meters, c.seconds, got, c.want)
		}
	}
}

func TestWholeTripAndInvalidTransitions(t *testing.T) {
	server := testServer(t)
	passenger, _ := signUp(t, server, "rider")
	stranger, _ := signUp(t, server, "rider")
	driver, driverID := signUp(t, server, "driver")
	other, otherID := signUp(t, server, "driver")
	trip := book(t, passenger)

	expect(t, "accept before offer", do(driver, trip, "accept"), 404)
	expect(t, "wrong token", system(t, server, "nope", trip, "offer", driverID), 401)
	expect(t, "browser cannot offer", do(driver, trip, "offer"), 404)
	expect(t, "offer", system(t, server, testToken, trip, "offer", driverID), 200)
	expect(t, "second offer", system(t, server, testToken, trip, "offer", otherID), 409)
	if _, seen := passenger.call("GET", "/trips/"+trip, nil); seen["driver"] != nil {
		t.Fatal("driver shown before accepting")
	}
	expect(t, "other driver accepts", do(other, trip, "accept"), 404)
	expect(t, "start before accept", do(driver, trip, "start"), 409)
	expect(t, "rider cannot accept", do(passenger, trip, "accept"), 403)
	expect(t, "accept", do(driver, trip, "accept"), 200)
	expect(t, "accept twice", do(driver, trip, "accept"), 200)
	expect(t, "decline after accept", do(driver, trip, "decline"), 409)
	expect(t, "complete early", do(driver, trip, "complete"), 409)
	expect(t, "arrive", do(driver, trip, "arrive"), 200)
	expect(t, "start", do(driver, trip, "start"), 200)
	expect(t, "cancel mid-ride", do(passenger, trip, "cancel"), 409)
	expect(t, "complete", do(driver, trip, "complete"), 200)
	expect(t, "complete twice", do(driver, trip, "complete"), 200)
	expect(t, "cancel after completion", do(passenger, trip, "cancel"), 409)

	status, seen := passenger.call("GET", "/trips/"+trip, nil)
	if status != 200 || seen["status"] != "completed" || seen["paid"] != true || seen["fare"] != float64(7300) {
		t.Fatalf("finished trip: %d %v", status, seen)
	}
	for name, c := range map[string]client{"stranger": stranger, "other driver": other} {
		if status, _ := c.call("GET", "/trips/"+trip, nil); status != 404 {
			t.Fatalf("%s read the trip: %d", name, status)
		}
		if _, list := c.call("GET", "/trips", nil); len(list["trips"].([]any)) != 0 {
			t.Fatalf("%s listed someone else's trip", name)
		}
	}
	if shown, _ := seen["driver"].(map[string]any); shown["plate"] == nil || shown["name"] == nil {
		t.Fatalf("assigned driver missing: %v", seen["driver"])
	}
	if created, _ := seen["createdAt"].(string); !strings.HasSuffix(created, "Z") {
		t.Fatalf("time not UTC: %q", created)
	}
	expect(t, "stranger cancels", do(stranger, trip, "cancel"), 404)
}

func TestSimultaneousRequestsMakeOneTrip(t *testing.T) {
	server := testServer(t)
	passenger, _ := signUp(t, server, "rider")
	for name, quotes := range map[string][]string{
		"same quote":       {quoteFor(t, passenger)},
		"different quotes": {quoteFor(t, passenger), quoteFor(t, passenger), quoteFor(t, passenger)},
	} {
		statuses := make([]int, 9)
		ids := make([]any, 9)
		var group sync.WaitGroup
		for i := range statuses {
			group.Add(1)
			go func() {
				defer group.Done()
				var body map[string]any
				statuses[i], body = passenger.call("POST", "/trips", map[string]any{"quoteId": quotes[i%len(quotes)]})
				ids[i] = body["id"]
			}()
		}
		group.Wait()
		made, distinct := 0, map[any]bool{}
		for i, status := range statuses {
			if status == 201 {
				made++
			}
			if ids[i] != nil {
				distinct[ids[i]] = true
			}
		}
		if made != 1 || len(distinct) != 1 {
			t.Fatalf("%s: created %d, trips %v, statuses %v", name, made, distinct, statuses)
		}
		for id := range distinct {
			expect(t, "cancel", do(passenger, id.(string), "cancel"), 200)
		}
	}
}

func TestOneDriverNeverGetsTwoTrips(t *testing.T) {
	server := testServer(t)
	_, driverID := signUp(t, server, "driver")
	var trips []string
	for range 6 {
		passenger, _ := signUp(t, server, "rider")
		trips = append(trips, book(t, passenger))
	}
	statuses := make([]int, len(trips))
	var group sync.WaitGroup
	for i, trip := range trips {
		group.Add(1)
		go func() {
			defer group.Done()
			statuses[i] = system(t, server, testToken, trip, "offer", driverID)
		}()
	}
	group.Wait()
	offered := 0
	for _, status := range statuses {
		if status == 200 {
			offered++
		} else if status != 409 {
			t.Fatalf("statuses %v", statuses)
		}
	}
	if offered != 1 {
		t.Fatalf("driver got %d offers", offered)
	}
}

func TestDeclineExpiryAndQuotes(t *testing.T) {
	server := testServer(t)
	passenger, _ := signUp(t, server, "rider")
	stranger, _ := signUp(t, server, "rider")
	driver, driverID := signUp(t, server, "driver")

	quote := quoteFor(t, passenger)
	if status, _ := stranger.call("POST", "/trips", map[string]any{"quoteId": quote}); status != 404 {
		t.Fatalf("used someone else's quote: %d", status)
	}
	if status, _ := passenger.call("POST", "/trips", map[string]any{"quoteId": quote, "fare": 1}); status != 400 {
		t.Fatalf("client-set fare: %d", status)
	}
	db := testDB(t)
	if _, err := db.Exec(context.Background(), `UPDATE quotes SET expires_at=now() WHERE id=$1`, quote); err != nil {
		t.Fatal(err)
	}
	if status, body := passenger.call("POST", "/trips", map[string]any{"quoteId": quote}); status != 409 || body["error"] != "quote_expired" {
		t.Fatalf("expired quote: %d %v", status, body)
	}

	trip := book(t, passenger)
	expect(t, "offer", system(t, server, testToken, trip, "offer", driverID), 200)
	expect(t, "decline", do(driver, trip, "decline"), 204)
	expect(t, "accept after decline", do(driver, trip, "accept"), 404)
	expect(t, "offer again", system(t, server, testToken, trip, "offer", driverID), 200)
	if _, err := db.Exec(context.Background(), `UPDATE trips SET offer_expires_at=now() WHERE id=$1`, trip); err != nil {
		t.Fatal(err)
	}
	expect(t, "accept too late", do(driver, trip, "accept"), 409)
	expect(t, "expire", system(t, server, testToken, trip, "expire", driverID), 200)
	expect(t, "no drivers", system(t, server, testToken, trip, "no-drivers", ""), 200)
	expect(t, "offer after giving up", system(t, server, testToken, trip, "offer", driverID), 409)
	book(t, passenger) // a finished trip no longer blocks a new one

	for body, want := range map[*map[string]any]int{
		{"pickup": map[string]any{"lat": 0, "lon": 80}, "dropoff": dropoff}: 422,
		{"pickup": map[string]any{"lat": 1, "lon": 80}, "dropoff": dropoff}: 503,
		{"pickup": pickup, "dropoff": pickup}:                               422,
		{"pickup": pickup}:                                                  400,
	} {
		if status, result := passenger.call("POST", "/quotes", *body); status != want {
			t.Errorf("quote %v: %d %v, want %d", *body, status, result, want)
		}
	}
}

func TestRecentPickupsAreInternalAndAnonymous(t *testing.T) {
	server := testServer(t)
	passenger, id := signUp(t, server, "rider")
	book(t, passenger)
	for token, want := range map[string]int{"": 401, testToken: 200} {
		request, _ := http.NewRequest("GET", server.URL+"/internal/recent-pickups", nil)
		request.Header.Set("X-Internal-Token", token)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != want {
			t.Fatalf("token %q: %d", token, response.StatusCode)
		}
		if want == 200 && (!strings.Contains(string(body), `"minutesAgo"`) || strings.Contains(string(body), id)) {
			t.Fatalf("body: %s", body)
		}
	}
}

// surgeNow is the surge dispatch would report; fakeSurge stands in for it.
var surgeNow, surgeBroken = 100, false

func fakeSurge(context.Context, point) (int, error) {
	if surgeBroken {
		return 0, context.DeadlineExceeded
	}
	return surgeNow, nil
}

func TestSurgeIsLockedIntoTheQuote(t *testing.T) {
	server := testServer(t)
	passenger, _ := signUp(t, server, "rider")
	defer func() { surgeNow, surgeBroken = 100, false }()
	price := func() (string, float64, float64) {
		status, q := passenger.call("POST", "/quotes", map[string]any{"pickup": pickup, "dropoff": dropoff})
		if status != 201 || q["normalFare"] != float64(7300) {
			t.Fatalf("quote: %d %v", status, q)
		}
		return q["id"].(string), q["fare"].(float64), q["surgePercent"].(float64)
	}

	surgeNow = 150
	quote, fare, percent := price()
	if fare != 11000 || percent != 150 { // 73 rupees x 1.5, to the rupee
		t.Fatalf("busy: %v at %v%%", fare, percent)
	}
	surgeNow = 200 // demand rises further before they book
	status, trip := passenger.call("POST", "/trips", map[string]any{"quoteId": quote})
	if status != 201 || trip["fare"] != float64(11000) || trip["surgePercent"] != float64(150) {
		t.Fatalf("price changed after quoting: %d %v", status, trip)
	}
	for reported, want := range map[int]float64{900: 200, 10: 100} {
		surgeNow = reported
		if _, _, percent := price(); percent != want {
			t.Errorf("surge %d accepted as %v", reported, percent)
		}
	}
	surgeNow, surgeBroken = 180, true
	if _, fare, percent := price(); fare != 7300 || percent != 100 {
		t.Fatalf("without a surge service: %v at %v%%", fare, percent)
	}
}

func TestOneRiderCountsOnceForDemand(t *testing.T) {
	server := testServer(t)
	count := func() int {
		request, _ := http.NewRequest("GET", server.URL+"/internal/recent-pickups", nil)
		request.Header.Set("X-Internal-Token", testToken)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		return strings.Count(string(body), "minutesAgo")
	}
	passenger, _ := signUp(t, server, "rider")
	before := count()
	for range 5 {
		expect(t, "cancel", do(passenger, book(t, passenger), "cancel"), 200)
	}
	if added := count() - before; added != 1 {
		t.Fatalf("one rider added %d requests", added)
	}
}

var driverElsewhere, locationDown = false, false

func fakeAt(context.Context, string, point) (bool, error) {
	if locationDown {
		return false, context.DeadlineExceeded
	}
	return !driverElsewhere, nil
}

// accepted returns a trip a driver has just accepted.
func accepted(t *testing.T, server *httptest.Server) (passenger, driver client, driverID, trip string) {
	passenger, _ = signUp(t, server, "rider")
	driver, driverID = signUp(t, server, "driver")
	trip = book(t, passenger)
	expect(t, "offer", system(t, server, testToken, trip, "offer", driverID), 200)
	expect(t, "accept", do(driver, trip, "accept"), 200)
	return passenger, driver, driverID, trip
}

func TestDriverMustBeThere(t *testing.T) {
	server := testServer(t)
	_, driver, _, trip := accepted(t, server)
	defer func() { driverElsewhere, locationDown = false, false }()

	driverElsewhere = true
	expect(t, "arrive from afar", do(driver, trip, "arrive"), 409)
	driverElsewhere, locationDown = false, true
	expect(t, "arrive, location unknown", do(driver, trip, "arrive"), 503)
	locationDown = false
	expect(t, "arrive", do(driver, trip, "arrive"), 200)
	expect(t, "start", do(driver, trip, "start"), 200)
	driverElsewhere = true
	expect(t, "complete from afar", do(driver, trip, "complete"), 409)
	driverElsewhere = false
	expect(t, "complete", do(driver, trip, "complete"), 200)
	driverElsewhere = true
	expect(t, "repeat after leaving", do(driver, trip, "complete"), 200)
}

func TestVanishedDriver(t *testing.T) {
	server := testServer(t)
	passenger, driver, driverID, trip := accepted(t, server)
	_, otherID := signUp(t, server, "driver")

	expect(t, "release wrong driver", system(t, server, testToken, trip, "release", otherID), 409)
	expect(t, "release", system(t, server, testToken, trip, "release", driverID), 200)
	if _, seen := passenger.call("GET", "/trips/"+trip, nil); seen["status"] != "requested" || seen["driverId"] != nil {
		t.Fatalf("after release: %v", seen)
	}
	expect(t, "old driver comes back", do(driver, trip, "arrive"), 404)
	// However old the booking, the search for a new driver starts afresh.
	if _, err := testDB(t).Exec(context.Background(), `UPDATE trips SET created_at = now() - interval '1 hour' WHERE id=$1`, trip); err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequest("GET", server.URL+"/internal/open-trips", nil)
	request.Header.Set("X-Internal-Token", testToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var work struct {
		Trips []openTrip `json:"trips"`
	}
	err = json.NewDecoder(response.Body).Decode(&work)
	response.Body.Close()
	i := slices.IndexFunc(work.Trips, func(o openTrip) bool { return o.ID == trip })
	if err != nil || i < 0 || work.Trips[i].AgeSeconds > 30 {
		t.Fatalf("released trip: %v %+v", err, work.Trips)
	}

	_, driver, driverID, trip = accepted(t, server)
	expect(t, "abandon before riding", system(t, server, testToken, trip, "abandon", driverID), 409)
	expect(t, "arrive", do(driver, trip, "arrive"), 200)
	expect(t, "start", do(driver, trip, "start"), 200)
	expect(t, "release mid-ride", system(t, server, testToken, trip, "release", driverID), 409)
	expect(t, "abandon", system(t, server, testToken, trip, "abandon", driverID), 200)
	expect(t, "complete abandoned ride", do(driver, trip, "complete"), 409)
}

func TestActionsAtTheSameMoment(t *testing.T) {
	server := testServer(t)
	db := testDB(t)
	paid := func(trip string) (n int) {
		if err := db.QueryRow(context.Background(), `SELECT count(*) FROM payments WHERE trip_id=$1`, trip).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	together := func(actions ...func() int) []int {
		results := make([]int, len(actions))
		var group sync.WaitGroup
		for i, action := range actions {
			group.Add(1)
			go func() {
				defer group.Done()
				results[i] = action()
			}()
		}
		group.Wait()
		return results
	}

	// The rider cancels just as the driver arrives: whichever wins, the trip ends cancelled.
	for range 5 {
		passenger, driver, _, trip := accepted(t, server)
		got := together(func() int { return do(passenger, trip, "cancel") }, func() int { return do(driver, trip, "arrive") })
		_, seen := passenger.call("GET", "/trips/"+trip, nil)
		if got[0] != 200 || seen["status"] != "cancelled" || (got[1] != 200 && got[1] != 409) {
			t.Fatalf("cancel/arrive: %v, %v", got, seen["status"])
		}
	}

	// A burst of "complete" takes payment once.
	_, driver, _, trip := accepted(t, server)
	expect(t, "arrive", do(driver, trip, "arrive"), 200)
	expect(t, "start", do(driver, trip, "start"), 200)
	complete := func() int { return do(driver, trip, "complete") }
	for _, status := range together(complete, complete, complete, complete, complete, complete) {
		expect(t, "complete", status, 200)
	}
	if n := paid(trip); n != 1 {
		t.Fatalf("paid %d times", n)
	}
}
