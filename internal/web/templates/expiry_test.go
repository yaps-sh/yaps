package templates

import (
	"testing"
	"time"
)

func TestExpiryOptionsDefaultConfig(t *testing.T) {
	got := ExpiryOptions(720 * time.Hour)
	want := []string{"1 hour", "1 day", "1 week", "30 days"}
	if len(got) != len(want) {
		t.Fatalf("got %d options %v, want %v", len(got), got, want)
	}
	for i, w := range want {
		if got[i].Label != w {
			t.Errorf("option %d: got %q, want %q", i, got[i].Label, w)
		}
	}
	if last := got[len(got)-1].Seconds; last != int64((720 * time.Hour).Seconds()) {
		t.Errorf("last option should be the configured max, got %d seconds", last)
	}
}

func TestExpiryOptionsCappedByConfig(t *testing.T) {
	got := ExpiryOptions(48 * time.Hour)
	want := []string{"1 hour", "1 day", "2 days"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i, w := range want {
		if got[i].Label != w {
			t.Errorf("option %d: got %q, want %q", i, got[i].Label, w)
		}
	}
}

func TestExpiryOptionsMaxNotWholeDays(t *testing.T) {
	got := ExpiryOptions(36 * time.Hour)
	want := []string{"1 hour", "1 day", "36 hours"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i, w := range want {
		if got[i].Label != w {
			t.Errorf("option %d: got %q, want %q", i, got[i].Label, w)
		}
	}
}

func TestTimeLeft(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := map[time.Duration]string{
		30 * time.Second:          "Expires soon",
		5 * time.Minute:           "5 minutes left",
		90 * time.Minute:          "1 hour left",
		25 * time.Hour:            "1 day left",
		720*time.Hour - time.Hour: "29 days left",
	}
	for d, want := range cases {
		if got := timeLeft(now.Add(d), now); got != want {
			t.Errorf("timeLeft(+%s) = %q, want %q", d, got, want)
		}
	}
}
