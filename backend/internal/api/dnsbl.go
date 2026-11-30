// Copyright (c) 2026 Carlo Savino — Over The Cloud — https://overthecloud.it
// SPDX-License-Identifier: MIT

package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (s *Server) dnsblCheck(c *gin.Context) {
	apps, _, _ := s.cache.Snapshot()
	host := forwardedHost(c)
	ip := clientIPFromRequest(c)
	app := findAppForHost(apps, host)
	blocked, msg, note := checkDNSBL(c.Request.Context(), ip, app, s.db)
	if note != "" {
		c.Header("X-Gate-DNSBL", note)
	}
	if blocked {
		c.Header("Content-Type", "text/plain")
		c.String(http.StatusForbidden, msg)
		return
	}
	c.Status(http.StatusOK)
}