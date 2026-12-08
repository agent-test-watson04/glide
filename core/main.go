// Command core owns accounts, trips, fares and payments.
package main

import (
	"context"
	"log"
	"net/http"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"

	"glide/dispatch/city"
	"glide/internal/auth"
	"glide/internal/httpx"
)

func main() {
	ctx := context.Background()
	signer, err := auth.NewSigner(httpx.Env("TOKEN_SECRET"))
	if err != nil {
		log.Fatal(err)
	}
	db, err := pgxpool.New(ctx, httpx.Env("DATABASE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	router := dispatchRouter("http://127.0.0.1:" + httpx.Env("DISPATCH_PORT"))
	var rank rankFunc // optional
	if port := os.Getenv("ML_PORT"); port != "" {
		rank = mlRanker("http://127.0.0.1:" + port)
	}
	handler, err := newHandler(ctx, db, signer, router, httpx.Env("INTERNAL_TOKEN"), rank,
		dispatchSurge("http://127.0.0.1:"+httpx.Env("DISPATCH_PORT"), httpx.Env("INTERNAL_TOKEN")))
	if err != nil {
		log.Fatal(err)
	}
	if err := httpx.Serve(httpx.Env("CORE_PORT"), handler); err != nil {
		log.Fatal(err)
	}
}

func newHandler(ctx context.Context, db *pgxpool.Pool, signer *auth.Signer, route routeFunc, internalToken string, rank rankFunc, surge surgeFunc) (http.Handler, error) {
	if err := migrate(ctx, db); err != nil {
		return nil, err
	}
	users, err := newAccounts(db, signer)
	if err != nil {
		return nil, err
	}
	roads, err := city.Load()
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	suggestions := &suggester{db: db, places: roads.Places, rank: rank}
	mux.HandleFunc("GET /suggestions", signer.Require(auth.Rider, suggestions.list))
	mux.HandleFunc("GET /health", httpx.Health(db.Ping))
	users.routes(mux)
	(&trips{db: db, signer: signer, route: route, surge: surge, internalToken: internalToken}).routes(mux)
	return mux, nil
}
