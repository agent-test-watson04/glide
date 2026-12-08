// Command history writes past rides in the simulated city as CSV, for training.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"runtime"
	"sync"
	"time"

	"glide/dispatch/city"
	"glide/sim/traffic"
)

func main() {
	days := flag.Int("days", 45, "days of history")
	perDay := flag.Int("per-day", 300, "rides each day")
	seed := flag.Uint64("seed", 1, "the same seed gives the same history")
	flag.Parse()

	roads, err := city.Load()
	if err != nil {
		log.Fatal(err)
	}
	random := rand.New(rand.NewPCG(*seed, 0))
	type ride struct {
		at       time.Time
		from, to city.Point
		route    city.Route
	}
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, traffic.Zone)
	var rides []ride
	for day := range *days {
		for range *perDay {
			// Most rides are in the day, some at night.
			hour := 7 + random.IntN(16)
			if random.IntN(10) == 0 {
				hour = random.IntN(24)
			}
			at := start.AddDate(0, 0, day).Add(time.Duration(hour)*time.Hour + time.Duration(random.IntN(3600))*time.Second)
			rides = append(rides, ride{at: at, from: roads.Node(random.IntN(roads.Nodes())), to: roads.Node(random.IntN(roads.Nodes()))})
		}
	}

	var group sync.WaitGroup
	workers := runtime.NumCPU()
	for w := range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			for i := w; i < len(rides); i += workers {
				route, err := roads.Route(rides[i].from, rides[i].to)
				if err == nil {
					rides[i].route = route
				}
			}
		}()
	}
	group.Wait()

	out := csv.NewWriter(os.Stdout)
	_ = out.Write([]string{"at", "from_lat", "from_lon", "to_lat", "to_lon", "distance_m", "route_s", "actual_s"})
	number := func(v float64) string { return fmt.Sprintf("%.6f", v) }
	for _, r := range rides {
		if r.route.DistanceMeters < 100 {
			continue
		}
		actual := traffic.Seconds(r.at, r.route.DurationSeconds, r.from, r.to, random)
		_ = out.Write([]string{r.at.Format(time.RFC3339), number(r.from.Lat), number(r.from.Lon), number(r.to.Lat), number(r.to.Lon),
			number(r.route.DistanceMeters), number(r.route.DurationSeconds), number(actual)})
	}
	out.Flush()
	if err := out.Error(); err != nil {
		log.Fatal(err)
	}
}
