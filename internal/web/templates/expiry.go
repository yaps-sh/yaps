package templates

import (
	"fmt"
	"strings"
	"time"

	"github.com/dustin/go-humanize"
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
		opts = append(opts, ExpiryOption{Seconds: int64(maxExpiry / time.Second), Label: formatExpiry(maxExpiry)})
	}
	return opts
}

// Limits are what someone can post with or without an account.
type Limits struct {
	Expiry  time.Duration
	MaxSize int64
}

func (l Limits) Lifetime() string {
	return formatExpiry(l.Expiry)
}

func (l Limits) Size() string {
	return strings.Replace(humanize.Bytes(uint64(l.MaxSize)), ".0 ", " ", 1)
}

// formatExpiry renders a maximum lifetime. The default for accounts is a bit over
// 365 days, which people know as a year.
func formatExpiry(d time.Duration) string {
	if years := d / (365 * day); years > 0 && d-years*365*day < 7*day {
		return plural(int64(years), "year")
	}
	return formatExactDuration(d)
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

// timeLeft describes how long until t, relative to now, for the paste view.
func timeLeft(t, now time.Time) string {
	remaining := t.Sub(now)
	if remaining < time.Minute {
		return "Expires soon"
	}
	return formatDuration(remaining) + " left"
}

func plural(n int64, unit string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", unit)
	}
	return fmt.Sprintf("%d %ss", n, unit)
}
