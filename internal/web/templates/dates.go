package templates

import "time"

func formatDate(t time.Time) string {
	return t.UTC().Format("Jan 2, 2006")
}

// formatDateString turns 2027-01-31 into Jan 31, 2027.
func formatDateString(date string) string {
	t, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	return formatDate(t)
}

// timeAgo describes how long ago t was, and falls back to the date after a month.
func timeAgo(t, now time.Time) string {
	ago := now.Sub(t)
	switch {
	case ago < time.Minute:
		return "Just now"
	case ago < 30*day:
		return formatDuration(ago) + " ago"
	default:
		return formatDate(t)
	}
}
