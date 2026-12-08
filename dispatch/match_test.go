package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"glide/dispatch/city"
)

type fakeCore struct {
	work   openWork
	busy   map[string]bool // drivers core refuses
	called []string
}

func (f *fakeCore) open(context.Context) (openWork, error) { return f.work, nil }

func (f *fakeCore) act(_ context.Context, trip, action, driver string) error {
	f.called = append(f.called, trip+" "+action+" "+driver)
	if action == "offer" && f.busy[driver] {
		return errDriverBusy
	}
	return nil
}

type fakeFleet []nearby

func (f fakeFleet) near(context.Context, city.Point) ([]nearby, error) { return f, nil }

func (f fakeFleet) position(_ context.Context, id string) (city.Point, bool, error) {
	for _, d := range f {
		if d.ID == id {
			return d.Point, true, nil
		}
	}
	return city.Point{}, false, nil
}

func TestMatching(t *testing.T) {
	roads, err := city.Load()
	if err != nil {
		t.Fatal(err)
	}
	pickup := roads.Places[0].Point
	here, far := nearby{"here", pickup}, nearby{"far", roads.Places[len(roads.Places)-1].Point}
	waiting := func(id string) openTrip { return openTrip{ID: id, Status: "requested", Pickup: pickup} }
	old := waiting("a")
	old.AgeSeconds = 500
	tried := waiting("a")
	tried.Tried = []string{"here"}

	for name, c := range map[string]struct {
		work openWork
		busy map[string]bool
		want []string
	}{
		"quickest driver wins":       {work: openWork{Trips: []openTrip{waiting("a")}}, want: []string{"a offer here"}},
		"one driver, one trip":       {work: openWork{Trips: []openTrip{waiting("a"), waiting("b"), waiting("c")}}, want: []string{"a offer here", "b offer far"}},
		"skips busy and tried":       {work: openWork{Trips: []openTrip{tried}}, want: []string{"a offer far"}},
		"falls back when refused":    {work: openWork{Trips: []openTrip{waiting("a")}}, busy: map[string]bool{"here": true}, want: []string{"a offer here", "a offer far"}},
		"gives up on old trips":      {work: openWork{Trips: []openTrip{old}, BusyDrivers: []string{"here", "far"}}, want: []string{"a no-drivers "}},
		"expires lapsed offers only": {work: openWork{Trips: []openTrip{{ID: "a", Status: "offered", DriverID: "here", OfferExpired: true}, {ID: "b", Status: "offered", DriverID: "far"}}}, want: []string{"a expire here"}},
	} {
		core := &fakeCore{work: c.work, busy: c.busy}
		m := &matcher{core: core, fleet: fakeFleet{far, here}, roads: roads, giveUp: time.Minute}
		if err := m.step(context.Background()); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(core.called, c.want) {
			t.Errorf("%s: got %v, want %v", name, core.called, c.want)
		}
	}
}

func TestVanishedDriversLoseTheRide(t *testing.T) {
	core := &fakeCore{work: openWork{Active: []activeTrip{
		{"waiting", "accepted", "gone"}, {"riding", "in_progress", "gone"}, {"fine", "accepted", "here"},
	}}}
	m := &matcher{core: core, fleet: fakeFleet{{ID: "here"}}, driverGrace: 30 * time.Millisecond, rideGrace: time.Hour}
	step := func() {
		if err := m.step(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	step()
	if len(core.called) != 0 {
		t.Fatalf("dropped at once: %v", core.called)
	}
	time.Sleep(40 * time.Millisecond)
	step()
	if !slices.Equal(core.called, []string{"waiting release gone"}) {
		t.Fatalf("got %v", core.called)
	}
	m.rideGrace, core.called = 30*time.Millisecond, nil
	step()
	if !slices.Contains(core.called, "riding abandon gone") {
		t.Fatalf("got %v", core.called)
	}
}
