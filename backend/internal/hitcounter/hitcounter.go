// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

// Package hitcounter buffers security-rule hit counts in memory.
//
// Counting hits with a synchronous UPDATE on the request path turned every
// matched request into a database write, which let an HTTP flood amplify into
// a flood against our own Postgres. Hits are now accumulated in memory and
// flushed periodically; the worst case on a crash is losing one flush window
// of counters, which is acceptable for a statistics field.
package hitcounter

import "sync"

type Counter struct {
	mu     sync.Mutex
	counts map[string]int64
}

func New() *Counter {
	return &Counter{counts: map[string]int64{}}
}

// Inc records a hit for id. It never blocks on I/O.
func (c *Counter) Inc(id string) {
	if id == "" {
		return
	}
	c.mu.Lock()
	c.counts[id]++
	c.mu.Unlock()
}

// Drain returns the pending counters and resets the buffer.
func (c *Counter) Drain() map[string]int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.counts) == 0 {
		return nil
	}
	out := c.counts
	c.counts = map[string]int64{}
	return out
}
