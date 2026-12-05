package templates

import (
	"fmt"
	"time"
)

const day = 24 * time.Hour

// ExpiryOption is one choice in the paste expiry picker.
type ExpiryOption struct {
	Seconds int64
	Label   string
}

var expiryPresets = []time.Duration{time.Hour, day, 7 * day, 30 * day}

// ExpiryOptions returns the expiry choices for the create form: every preset
// shorter than maxExpiry, followed by maxExpiry itself. The server caps any
// requested expiry at maxExpiry, so longer presets are left out. The last
// option is the default.
func ExpiryOptions(maxExpiry time.Duration) []ExpiryOption {
	var opts []ExpiryOption
	for _, d := range expiryPresets {
		if d < maxExpiry {
			opts = append(opts, ExpiryOption{Seconds: int64(d / time.Second), Label: formatDuration(d)})
		}
	}
	if maxExpiry > 0 {
		opts = append(opts, ExpiryOption{Seconds: int64(maxExpiry / time.Second), Label: formatExactDuration(maxExpiry)})
	}
	return opts
}

// formatDuration renders a duration in the largest whole unit that fits,
// e.g. "1 hour", "7 days" or "1 week".
func formatDuration(d time.Duration) string {
	switch {
	case d >= 7*day && d%(7*day) == 0 && d < 30*day:
		return plural(int64(d/(7*day)), "week")
	case d >= day:
		return plural(int64(d/day), "day")
	case d >= time.Hour:
		return plural(int64(d/time.Hour), "hour")
	default:
		return plural(max(int64(d/time.Minute), 1), "minute")
	}
}

// formatExactDuration renders a duration in the largest unit that divides it
// evenly, so a configured max like 36h reads "36 hours" rather than "1 day".
func formatExactDuration(d time.Duration) string {
	switch {
	case d%(7*day) == 0 && d < 30*day:
		return plural(int64(d/(7*day)), "week")
	case d%day == 0:
		return plural(int64(d/day), "day")
	case d%time.Hour == 0:
		return plural(int64(d/time.Hour), "hour")
	default:
		return plural(max(int64(d/time.Minute), 1), "minute")
	}
}

// expiresIn describes how long until t, relative to now, for the paste view.
func expiresIn(t, now time.Time) string {
	remaining := t.Sub(now)
	if remaining < time.Minute {
		return "expires soon"
	}
	return "expires in " + formatDuration(remaining)
}

func plural(n int64, unit string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", unit)
	}
	return fmt.Sprintf("%d %ss", n, unit)
}
