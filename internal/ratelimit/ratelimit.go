// Package ratelimit limits how many requests each client can make in a window
// of time. Counts are kept in memory, so they reset when the process restarts.
package ratelimit

import (
	"net/netip"
	"sync"
	"time"
)

// Limiter allows each client up to max requests per window. A client's window
// starts with its first request.
type Limiter struct {
	max    int
	window time.Duration
	now    func() time.Time

	mu        sync.Mutex
	clients   map[netip.Prefix]*client
	nextSweep time.Time
}

type client struct {
	count  int
	resets time.Time
}

func New(max int, window time.Duration) *Limiter {
	return &Limiter{
		max:     max,
		window:  window,
		now:     time.Now,
		clients: make(map[netip.Prefix]*client),
	}
}

// Allow counts a request from ip. When the client is over the limit it returns
// false and how long until its window resets.
func (l *Limiter) Allow(ip netip.Addr) (bool, time.Duration) {
	key := clientKey(ip)

	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.sweep(now)

	c, ok := l.clients[key]
	if !ok || !now.Before(c.resets) {
		c = &client{resets: now.Add(l.window)}
		l.clients[key] = c
	}
	if c.count >= l.max {
		return false, c.resets.Sub(now)
	}
	c.count++
	return true, 0
}

// sweep drops clients whose window has passed, at most once per window, so the
// map only holds recent clients.
func (l *Limiter) sweep(now time.Time) {
	if now.Before(l.nextSweep) {
		return
	}
	for key, c := range l.clients {
		if !now.Before(c.resets) {
			delete(l.clients, key)
		}
	}
	l.nextSweep = now.Add(l.window)
}

// clientKey groups IPv6 addresses by /64, the smallest block a single customer
// normally gets. Otherwise one machine could switch addresses to dodge the limit.
func clientKey(ip netip.Addr) netip.Prefix {
	ip = ip.Unmap().WithZone("")
	bits := ip.BitLen()
	if ip.Is6() {
		bits = 64
	}
	return netip.PrefixFrom(ip, bits).Masked()
}
