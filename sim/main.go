// Command sim runs fake drivers so the app has cars to dispatch.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"glide/dispatch/city"
	"glide/internal/httpx"
	"glide/sim/driver"
)

func main() {
	count := flag.Int("drivers", 10, "number of drivers")
	speedup := flag.Float64("speed", 3, "times faster than real driving")
	decline := flag.Float64("decline", 0.1, "share of offers refused")
	flag.Parse()

	core := "http://127.0.0.1:" + httpx.Env("CORE_PORT")
	dispatch := "http://127.0.0.1:" + httpx.Env("DISPATCH_PORT")
	// The same password every run, without writing one into the code.
	sum := sha256.Sum256([]byte("sim:" + httpx.Env("TOKEN_SECRET")))
	password := hex.EncodeToString(sum[:16])

	roads, err := city.Load()
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var group sync.WaitGroup
	var drivers []*driver.Driver
	for i := 1; i <= *count; i++ {
		d := &driver.Driver{Client: driver.NewClient(core, dispatch), Speedup: *speedup, Tick: time.Second,
			Decline: *decline, At: roads.Places[rand.IntN(len(roads.Places))].Point}
		_, err := d.SignUp(ctx, map[string]any{
			"email": fmt.Sprintf("sim-driver-%d@glide.test", i), "password": password,
			"name": fmt.Sprintf("Sim driver %d", i), "role": "driver",
			"vehicle": map[string]any{"model": "Swift", "plate": fmt.Sprintf("SIM%04d", i)},
		})
		if err != nil {
			log.Fatalf("driver %d: %v", i, err)
		}
		drivers = append(drivers, d)
		group.Add(1)
		go func() {
			defer group.Done()
			d.Run(ctx, log.Printf)
		}()
	}
	log.Printf("%d drivers online; Ctrl+C to stop", *count)
	group.Wait()
	// Go offline at once instead of waiting to be timed out.
	for _, d := range drivers {
		bye, cancel := context.WithTimeout(context.Background(), time.Second)
		_, _ = d.Call(bye, http.MethodPost, d.Dispatch+"/drivers/offline", nil, nil)
		cancel()
	}
}
