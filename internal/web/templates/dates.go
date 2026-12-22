package templates

import "time"

func formatDate(t time.Time) string {
	return t.UTC().Format("Jan 2, 2006")
}

func formatDateTime(t time.Time) string {
	return t.UTC().Format("Jan 2, 2006 15:04 UTC")
}

func timeAgo(t, now time.Time) string {
	ago := now.Sub(t)
	switch {
	case ago < time.Minute:
		return "just now"
	case ago < 30*day:
		return formatDuration(ago) + " ago"
	default:
		return formatDate(t)
	}
}
