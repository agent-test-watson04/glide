// Package e2e runs the real core and dispatch services together.
package e2e

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"glide/dispatch/city"
	"glide/sim/driver"
)

const (
	riders  = 50
	drivers = 10
)

func freePort(t *testing.T) string {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return fmt.Sprint(listener.Addr().(*net.TCPAddr).Port)
}

// start builds and runs core and dispatch against a throwaway database and Redis.
func start(t *testing.T, databaseURL, redisURL string) (core, dispatch string) {
	bin := t.TempDir()
	if out, err := exec.Command("go", "build", "-o", bin+string(filepath.Separator), "glide/core", "glide/dispatch").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	corePort, dispatchPort := freePort(t), freePort(t)
	env := append(os.Environ(), "DATABASE_URL="+databaseURL, "REDIS_URL="+redisURL,
		"CORE_PORT="+corePort, "DISPATCH_PORT="+dispatchPort, "TOKEN_SECRET="+strings.Repeat("e", 32),
		"INTERNAL_TOKEN=e2e-internal", "ML_PORT=", "MATCH_INTERVAL=100ms")
	core, dispatch = "http://127.0.0.1:"+corePort, "http://127.0.0.1:"+dispatchPort
	for name, url := range map[string]string{"core": core, "dispatch": dispatch} {
		process := exec.Command(filepath.Join(bin, name))
		process.Env = env
		if err := process.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = process.Process.Kill(); _, _ = process.Process.Wait() })
		deadline := time.Now().Add(15 * time.Second)
		for {
			response, err := http.Get(url + "/health")
			if err == nil {
				response.Body.Close()
				if response.StatusCode == 200 {
					break
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s did not start", name)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	return core, dispatch
}

func TestFiftyRidersTenDrivers(t *testing.T) {
	databaseURL, redisURL := os.Getenv("E2E_DATABASE_URL"), os.Getenv("E2E_REDIS_URL")
	if databaseURL == "" || redisURL == "" {
		t.Skip("E2E_DATABASE_URL and E2E_REDIS_URL not set; run scripts/test.sh")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	options, err := redis.ParseURL(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	cache := redis.NewClient(options)
	defer cache.Close()
	if err := cache.FlushDB(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	core, dispatch := start(t, databaseURL, redisURL)
	roads, err := city.Load()
	if err != nil {
		t.Fatal(err)
	}
	// Places close enough together that every driver is within search range of every pickup.
	var places []city.Point
	for _, p := range roads.Places {
		if city.Metres(p.Point, roads.Places[0].Point) < 1400 {
			places = append(places, p.Point)
		}
	}
	anywhere := func() city.Point { return places[rand.IntN(len(places))] }
	run := fmt.Sprint(rand.Uint32())
	account := func(role string, i int) map[string]any {
		a := map[string]any{"email": fmt.Sprintf("%s%d-%s@example.test", role, i, run),
			"password": "a-long-password", "name": role, "role": role}
		if role == "driver" {
			a["vehicle"] = map[string]any{"model": "Swift", "plate": fmt.Sprintf("E%d%s", i, run)[:10]}
		}
		return a
	}

	var running sync.WaitGroup
	driving, stopDriving := context.WithCancel(ctx)
	defer func() { stopDriving(); running.Wait() }()
	for i := range drivers {
		d := &driver.Driver{Client: driver.NewClient(core, dispatch), At: anywhere(), Speedup: 600, Tick: 100 * time.Millisecond}
		switch i {
		case 0:
			d.Ignore = 1 // lets one offer lapse
		case 1:
			d.Decline = 0.5
		}
		if _, err := d.SignUp(ctx, account("driver", i)); err != nil {
			t.Fatal(err)
		}
		running.Add(1)
		go func() {
			defer running.Done()
			d.Run(driving, t.Logf)
		}()
	}

	var booking sync.WaitGroup
	for i := range riders {
		booking.Add(1)
		go func() {
			defer booking.Done()
			c := driver.NewClient(core, dispatch)
			if _, err := c.SignUp(ctx, account("rider", i)); err != nil {
				t.Error(err)
				return
			}
			from := anywhere()
			to := anywhere()
			for city.Metres(from, to) < 300 {
				to = anywhere()
			}
			var quote struct {
				ID string `json:"id"`
			}
			if _, err := c.Call(ctx, "POST", core+"/quotes", map[string]any{"pickup": from, "dropoff": to}, &quote); err != nil {
				t.Error(err)
				return
			}
			if _, err := c.Call(ctx, "POST", core+"/trips", map[string]any{"quoteId": quote.ID}, nil); err != nil {
				t.Error(err)
			}
		}()
	}
	booking.Wait()

	db, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	count := func(query string) (n int) {
		if err := db.QueryRow(ctx, query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for count(`SELECT count(*) FROM trips WHERE status='completed'`) < riders {
		if ctx.Err() != nil || count(`SELECT count(*) FROM trips WHERE status='no_drivers'`) > 0 {
			t.Fatalf("not all rides finished: %d completed", count(`SELECT count(*) FROM trips WHERE status='completed'`))
		}
		time.Sleep(200 * time.Millisecond)
	}

	// Replay the history: a driver must never be given a trip while holding another.
	rows, err := db.Query(ctx, `SELECT trip_id::text, action, coalesce(driver_id::text,'') FROM trip_events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	holding := map[string]string{}
	offers, used := map[string]int{}, map[string]bool{}
	var trip, action, who string
	_, err = pgx.ForEachRow(rows, []any{&trip, &action, &who}, func() error {
		offers[action]++
		switch action {
		case "offer":
			if other := holding[who]; other != "" {
				t.Errorf("driver %s offered %s while holding %s", who, trip, other)
			}
			holding[who], used[who] = trip, true
		case "decline", "expire", "complete":
			delete(holding, who)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if paid := count(`SELECT count(*) FROM payments`); paid != riders {
		t.Errorf("payments: %d", paid)
	}
	if len(used) != drivers || offers["expire"] == 0 {
		t.Errorf("drivers used %d, expired offers %d", len(used), offers["expire"])
	}
	t.Logf("%d completed by %d drivers: %d offers, %d declined, %d lapsed",
		riders, len(used), offers["offer"], offers["decline"], offers["expire"])
}
