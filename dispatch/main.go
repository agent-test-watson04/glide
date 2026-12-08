// Command dispatch tracks driver locations, matches rides and pushes live updates.
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/redis/go-redis/v9"

	"glide/dispatch/city"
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
	mux := http.NewServeMux()
	mapRoutes(mux, roads)
	mux.HandleFunc("GET /health", httpx.Health(func(ctx context.Context) error { return cache.Ping(ctx).Err() }))
	if err := httpx.Serve(httpx.Env("DISPATCH_PORT"), mux); err != nil {
		log.Fatal(err)
	}
}
