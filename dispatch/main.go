// Command dispatch tracks driver locations, matches rides and pushes live updates.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/redis/go-redis/v9"

	"glide/dispatch/city"
	"glide/internal/auth"
	"glide/internal/httpx"
)

func main() {
	options, err := redis.ParseURL(httpx.Env("REDIS_URL"))
	if err != nil {
		log.Fatal(err)
	}
	cache := redis.NewClient(options)
	defer cache.Close()
	roads, err := city.Load()
	if err != nil {
		log.Fatal(err)
	}
	signer, err := auth.NewSigner(httpx.Env("TOKEN_SECRET"))
	if err != nil {
		log.Fatal(err)
	}
	fleet := &drivers{cache}
	var eta *predictor // optional
	var mlURL string
	if port := os.Getenv("ML_PORT"); port != "" {
		mlURL = "http://127.0.0.1:" + port
		eta = newPredictor(mlURL)
	}
	core := newCoreClient("http://127.0.0.1:"+httpx.Env("CORE_PORT"), httpx.Env("INTERNAL_TOKEN"))
	matcher := &matcher{
		core:   core,
		fleet:  fleet,
		eta:    eta,
		roads:  roads,
		giveUp: duration("MATCH_TIMEOUT", 2*time.Minute),
		pause:  duration("MATCH_INTERVAL", time.Second),

		driverGrace: duration("DRIVER_GRACE", time.Minute),
		rideGrace:   duration("RIDE_GRACE", 10*time.Minute),
	}
	go matcher.run(context.Background())

	mux := http.NewServeMux()
	mapRoutes(mux, roads, eta)
	fleet.routes(mux, signer)
	live := &live{core: core, roads: roads, eta: eta, locate: fleet.position, every: time.Second}
	live.routes(mux, signer)
	forecast := &demand{recent: core.recentPickups, url: mlURL, every: duration("DEMAND_REFRESH", 15*time.Second)}
	forecast.routes(mux, signer)
	(&surge{forecast: forecast.forecast, fleet: fleet, core: core, token: httpx.Env("INTERNAL_TOKEN")}).routes(mux)
	mux.HandleFunc("GET /health", httpx.Health(func(ctx context.Context) error { return cache.Ping(ctx).Err() }))
	if err := httpx.Serve(httpx.Env("DISPATCH_PORT"), mux); err != nil {
		log.Fatal(err)
	}
}

// duration reads an optional setting such as "100ms".
func duration(name string, fallback time.Duration) time.Duration {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		log.Fatalf("%s: invalid duration %q", name, value)
	}
	return d
}
