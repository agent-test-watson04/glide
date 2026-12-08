package driver

import (
	"math"
	"testing"

	"glide/dispatch/city"
)

func TestAdvance(t *testing.T) {
	start := city.Point{Lat: 13, Lon: 80}
	path := []city.Point{{Lat: 13.001, Lon: 80}, {Lat: 13.001, Lon: 80.001}}
	first := city.Metres(start, path[0])

	at, rest := Advance(start, path, first/2)
	if len(rest) != 2 || math.Abs(city.Metres(start, at)-first/2) > 1 {
		t.Fatalf("half way: %v, %d left", at, len(rest))
	}
	at, rest = Advance(start, path, first+10)
	if len(rest) != 1 || math.Abs(city.Metres(path[0], at)-10) > 1 {
		t.Fatalf("round the corner: %v, %d left", at, len(rest))
	}
	if at, rest = Advance(start, path, 1e6); rest != nil || at != path[1] {
		t.Fatalf("end: %v %v", at, rest)
	}
}
