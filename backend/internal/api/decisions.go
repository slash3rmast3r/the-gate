// Copyright (c) 2026 Carlo Savino — Over The Cloud — https://overthecloud.it
// SPDX-License-Identifier: MIT

package api

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/overthecloud/the-gate/internal/store"
)

func (s *Server) deleteDecision(c *gin.Context) {
	scope := c.Query("scope")
	value := c.Query("value")
	id, _ := strconv.Atoi(c.Query("id"))

	var err error
	if id > 0 {
		err = s.cs.DeleteDecisionByID(id)
	} else if value != "" {
		err = s.cs.DeleteDecision(scope, value)
	} else {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id or value required"})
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
