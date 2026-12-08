// Package traffic is the simulated city's congestion. It stands in for the real world:
// the router knows nothing about it, and the ETA model has to learn it from past rides.
package traffic

import (
	"math"
	"math/rand/v2"
	"time"

	"glide/dispatch/city"
)

// Zone is the local time of the simulated city.
var Zone = time.FixedZone("IST", 5*3600+30*60)

// The crowded shopping streets around Pondy Bazaar and Ranganathan Street.
var market = city.Point{Lat: 13.0405, Lon: 80.2330}

// Seconds of waiting at junctions that every ride has, however short.
const signalWait = 40

// Factor is how many times longer than free-flowing roads a ride takes.
func Factor(at time.Time, from, to city.Point) float64 {
	at = at.In(Zone)
	hour := float64(at.Hour()) + float64(at.Minute())/60
	weekend := at.Weekday() == time.Saturday || at.Weekday() == time.Sunday
	peak := func(centre, width float64) float64 { return math.Exp(-math.Pow((hour-centre)/width, 2)) }

	// Office rush on weekdays, shoppers on weekend afternoons.
	rush := 0.7*peak(9, 1.2) + 0.9*peak(18.5, 1.6)
	shopping := 0.25 * peak(17, 3)
	if weekend {
		rush = 0.15 * peak(11, 2)
		shopping = 0.7 * peak(18, 2.5)
	}
	factor := 1.05 + rush
	if city.Metres(from, market) < 600 || city.Metres(to, market) < 600 {
		factor += shopping + 0.15
	}
	if hour < 6 || hour >= 23 {
		factor = 0.9
	}
	return factor
}

// Seconds is how long one ride actually takes, including luck.
func Seconds(at time.Time, routeSeconds float64, from, to city.Point, random *rand.Rand) float64 {
	return (routeSeconds*Factor(at, from, to) + signalWait) * math.Exp(random.NormFloat64()*0.12)
}
