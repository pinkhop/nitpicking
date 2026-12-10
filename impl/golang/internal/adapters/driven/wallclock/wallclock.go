// Package wallclock provides the production UTC system clock adapter for core.ForReadingTime.
package wallclock

import "time"

// Clock reads the host system's current UTC wall-clock time.
type Clock struct{}

// Now returns the current UTC instant.
func (Clock) Now() time.Time {
	return time.Now().UTC()
}
