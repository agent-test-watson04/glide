// Command core owns accounts, trips, fares and payments.
package main

import (
	"context"
	"log"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"glide/internal/httpx"
)

func main() {
	db, err := pgxpool.New(context.Background(), httpx.Env("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", httpx.Health(db.Ping))
	if err := httpx.Serve(httpx.Env("CORE_PORT"), mux); err != nil {
		log.Fatal(err)
	}
}
