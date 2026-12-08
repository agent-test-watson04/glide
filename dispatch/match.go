package main

import (
	"context"
	"errors"
	"log"
	"slices"
	"time"

	"glide/dispatch/city"
)

// How many of the closest drivers get a real road ETA before choosing.
const shortlist = 5

type fleet interface {
	near(ctx context.Context, p city.Point) ([]nearby, error)
}

// matcher offers each waiting trip to the driver who can reach the rider soonest.
type matcher struct {
	core   coreAPI
	fleet  fleet
	roads  *city.Map
	eta    *predictor
	giveUp time.Duration
	pause  time.Duration
}

func (m *matcher) run(ctx context.Context) {
	for {
		if err := m.step(ctx); err != nil {
			log.Printf("matching: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(m.pause):
		}
	}
}

// step makes one pass over the waiting trips, oldest first.
func (m *matcher) step(ctx context.Context) error {
	work, err := m.core.open(ctx)
	if err != nil {
		return err
	}
	busy := map[string]bool{}
	for _, id := range work.BusyDrivers {
		busy[id] = true
	}
	for _, trip := range work.Trips {
		switch {
		case trip.Status == "offered" && trip.OfferExpired:
			err = m.core.act(ctx, trip.ID, "expire", trip.DriverID)
		case trip.Status == "requested":
			err = m.offer(ctx, trip, busy)
		default:
			err = nil
		}
		// One trip failing (for example cancelled a moment ago) must not stop the rest.
		if err != nil {
			log.Printf("trip %s: %v", trip.ID, err)
		}
	}
	return nil
}

func (m *matcher) offer(ctx context.Context, trip openTrip, busy map[string]bool) error {
	candidates, err := m.fleet.near(ctx, trip.Pickup)
	if err != nil {
		return err
	}
	for _, driver := range m.rank(ctx, trip, candidates, busy) {
		err := m.core.act(ctx, trip.ID, "offer", driver)
		if errors.Is(err, errDriverBusy) {
			busy[driver] = true
			continue
		}
		if err == nil {
			busy[driver] = true
		}
		return err
	}
	if trip.AgeSeconds > m.giveUp.Seconds() {
		return m.core.act(ctx, trip.ID, "no-drivers", "")
	}
	return nil
}

// rank drops busy and already-asked drivers, then orders the closest few by driving time.
func (m *matcher) rank(ctx context.Context, trip openTrip, candidates []nearby, busy map[string]bool) []string {
	type scored struct {
		id      string
		seconds float64
	}
	var best []scored
	var legs []leg
	for _, c := range candidates {
		if busy[c.ID] || slices.Contains(trip.Tried, c.ID) {
			continue
		}
		route, err := m.roads.Route(c.Point, trip.Pickup)
		if err != nil {
			continue
		}
		best = append(best, scored{id: c.ID})
		legs = append(legs, legFor(c.Point, trip.Pickup, route))
		if len(best) == shortlist {
			break
		}
	}
	for i, seconds := range m.eta.seconds(ctx, legs...) {
		best[i].seconds = seconds
	}
	slices.SortStableFunc(best, func(a, b scored) int {
		if a.seconds < b.seconds {
			return -1
		}
		if a.seconds > b.seconds {
			return 1
		}
		return 0
	})
	ids := make([]string, len(best))
	for i, s := range best {
		ids[i] = s.id
	}
	return ids
}
