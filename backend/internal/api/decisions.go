// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/overthecloud/the-gate/internal/store"
)

func (s *Server) deleteDecision(c *gin.Context) {
	if all := strings.EqualFold(c.Query("all"), "true") || c.Query("all") == "1"; all {
		n, err := s.cs.DeleteAllDecisions()
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
			return
		}
		detail := "all"
		if n >= 0 {
			detail = "removed=" + strconv.Itoa(n)
		}
		store.AddAudit(s.db, c.GetString("user"), "unblock-all", "decisions", detail)
		c.JSON(http.StatusOK, gin.H{"ok": true, "removed": n})
		return
	}

	scope := c.Query("scope")
	value := c.Query("value")
	id, _ := strconv.Atoi(c.Query("id"))

	var err error
	if id > 0 {
		err = s.cs.DeleteDecisionByID(id)
	} else if value != "" {
		err = s.cs.DeleteDecision(scope, value)
	} else {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id, value, or all=1 required"})
		return
	}
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	target := value
	if target == "" {
		target = "id:" + strconv.Itoa(id)
	}
	store.AddAudit(s.db, c.GetString("user"), "unblock", target, scope)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
