package traffic

import (
	"testing"
	"time"

	"glide/dispatch/city"
)

func TestFactor(t *testing.T) {
	away := city.Point{Lat: 13.050, Lon: 80.245}
	at := func(day, hour int) time.Time { return time.Date(2026, 10, day, hour, 0, 0, 0, Zone) }
	weekdayEvening, weekdayNight := Factor(at(6, 18), away, away), Factor(at(6, 2), away, away) // Tuesday
	if weekdayEvening <= Factor(at(6, 14), away, away) || weekdayNight >= 1 {
		t.Fatalf("evening %v, night %v", weekdayEvening, weekdayNight)
	}
	if Factor(at(10, 18), market, away) <= Factor(at(10, 18), away, away) { // Saturday
		t.Fatal("the market should be slower on a Saturday evening")
	}
}
