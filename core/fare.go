package main

// Amounts are in paise (100 paise = 1 rupee).
const (
	baseFare    = 4000
	perKm       = 1200
	perMinute   = 150
	minimumFare = 6000
)

// fare is a plain formula so that every price can be explained.
func fare(meters, seconds int) int {
	total := baseFare + perKm*meters/1000 + perMinute*seconds/60
	total = (total + 50) / 100 * 100 // whole rupees
	return max(total, minimumFare)
}

// surged raises a fare by the surge percentage, keeping whole rupees.
func surged(amount, percent int) int { return (amount*percent/100 + 50) / 100 * 100 }
