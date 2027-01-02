// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package api

import (
	"sync"
	"time"

	"github.com/overthecloud/the-gate/internal/settings"
)

// dnsblTTL keeps a verdict long enough to spare the resolver during a flood
// without pinning a stale listing for hours.
const (
	dnsblTTLListed    = 10 * time.Minute
	dnsblTTLClean     = 5 * time.Minute
	dnsblCacheMaxSize = 20000
)

type dnsblVerdict struct {
	listed bool
	exp    time.Time
}

// dnsblCache avoids one synchronous DNS round-trip per request. Without it a
// single client could hold a request open for the full lookup timeout on every
// hit, and a flood multiplied that across the whole worker pool.
type dnsblCache struct {
	mu sync.RWMutex
	m  map[string]dnsblVerdict

	zonesMu sync.Mutex
	zones   string
	zonesAt time.Time
}

func newDNSBLCache() *dnsblCache {
	return &dnsblCache{m: map[string]dnsblVerdict{}}
}

// dnsblZones returns the configured zones, refreshing from the database at
// most once a minute. settings.LoadOps issues several SELECTs and previously
// ran on every single request that reached the DNSBL stage.
func (s *Server) dnsblZones() string {
	c := s.dnsbl
	c.zonesMu.Lock()
	defer c.zonesMu.Unlock()
	if time.Since(c.zonesAt) < time.Minute && !c.zonesAt.IsZero() {
		return c.zones
	}
	c.zones = settings.LoadOps(s.db).DNSBLZones
	c.zonesAt = time.Now()
	return c.zones
}

func (c *dnsblCache) get(ip string) (listed, ok bool) {
	c.mu.RLock()
	v, found := c.m[ip]
	c.mu.RUnlock()
	if !found || time.Now().After(v.exp) {
		return false, false
	}
	return v.listed, true
}

func (c *dnsblCache) set(ip string, listed bool) {
	ttl := dnsblTTLClean
	if listed {
		ttl = dnsblTTLListed
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Bounded memory: drop expired entries first, then the whole map if the
	// cache is still oversized, so an IP-rotating flood cannot grow it forever.
	if len(c.m) >= dnsblCacheMaxSize {
		now := time.Now()
		for k, v := range c.m {
			if now.After(v.exp) {
				delete(c.m, k)
			}
		}
		if len(c.m) >= dnsblCacheMaxSize {
			c.m = make(map[string]dnsblVerdict, dnsblCacheMaxSize/2)
		}
	}
	c.m[ip] = dnsblVerdict{listed: listed, exp: time.Now().Add(ttl)}
}
