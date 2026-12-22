package ratelimit

import (
	"net/netip"
	"testing"
	"time"
)

func newTestLimiter(max int, window time.Duration) (*Limiter, *time.Time) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := New(max, window)
	l.now = func() time.Time { return now }
	return l, &now
}

func TestAllow(t *testing.T) {
	l, now := newTestLimiter(2, time.Hour)
	a, b := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")

	for i := range 2 {
		if ok, _ := l.Allow(a); !ok {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}

	*now = now.Add(20 * time.Minute)
	ok, retry := l.Allow(a)
	if ok {
		t.Fatal("request over the limit should be refused")
	}
	if retry != 40*time.Minute {
		t.Errorf("retry = %v, want 40m", retry)
	}
	if ok, _ := l.Allow(b); !ok {
		t.Error("another client should have its own limit")
	}

	*now = now.Add(40 * time.Minute)
	if ok, _ := l.Allow(a); !ok {
		t.Error("the limit should reset after the window")
	}
}

func TestAllowGroupsAddresses(t *testing.T) {
	tests := []struct {
		name, first, second string
		shared              bool
	}{
		{"same IPv6 /64", "2001:db8::1", "2001:db8::ffff:2", true},
		{"different IPv6 /64", "2001:db8::1", "2001:db8:0:1::1", false},
		{"IPv4 mapped to IPv6", "192.0.2.1", "::ffff:192.0.2.1", true},
		{"IPv6 zone", "fe80::1%eth0", "fe80::1%eth1", true},
		{"neighbouring IPv4", "192.0.2.1", "192.0.2.2", false},
	}
	for _, tt := range tests {
		l, _ := newTestLimiter(1, time.Hour)
		l.Allow(netip.MustParseAddr(tt.first))
		ok, _ := l.Allow(netip.MustParseAddr(tt.second))
		if ok == tt.shared {
			t.Errorf("%s: shared limit = %v, want %v", tt.name, !ok, tt.shared)
		}
	}
}

func TestSweepDropsOldClients(t *testing.T) {
	l, now := newTestLimiter(1, time.Hour)
	for i := range 100 {
		l.Allow(netip.AddrFrom4([4]byte{192, 0, 2, byte(i)}))
	}
	*now = now.Add(2 * time.Hour)
	l.Allow(netip.MustParseAddr("198.51.100.1"))
	if len(l.clients) != 1 {
		t.Errorf("limiter still holds %d clients, want 1", len(l.clients))
	}
}
