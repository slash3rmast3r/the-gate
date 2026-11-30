// Copyright (c) 2026 Carlo Savino — Over The Cloud — https://overthecloud.it
// SPDX-License-Identifier: MIT

package api

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

func parseCountryCodes(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t' || r == ';'
	})
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, p := range parts {
		p = strings.ToUpper(strings.TrimSpace(p))
		if len(p) != 2 || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// geoCheck is called by Traefik forwardAuth for country blocking (legacy endpoint).
func (s *Server) geoCheck(c *gin.Context) {
	apps, _, _ := s.cache.Snapshot()
	host := forwardedHost(c)
	ip := clientIPFromRequest(c)
	app := findAppForHost(apps, host)
	if blocked, msg := checkGeoBlock(ip, app, s.cfg.GeoIPDBPath); blocked {
		c.Header("Content-Type", "text/plain")
		c.String(http.StatusForbidden, msg)
		return
	}
	c.Status(http.StatusOK)
}