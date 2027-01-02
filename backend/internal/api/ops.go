// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/overthecloud/the-gate/internal/backup"
	"github.com/overthecloud/the-gate/internal/errorpages"
	"github.com/overthecloud/the-gate/internal/notify"
	"github.com/overthecloud/the-gate/internal/settings"
	"github.com/overthecloud/the-gate/internal/store"
	"github.com/overthecloud/the-gate/internal/traffic"
)

func (s *Server) getSettings(c *gin.Context) {
	c.JSON(http.StatusOK, settings.RedactOps(settings.LoadOps(s.db)))
}

func (s *Server) putSettings(c *gin.Context) {
	var ops settings.OpsConfig
	if err := c.BindJSON(&ops); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	current := settings.LoadOps(s.db)
	if err := settings.SaveOps(s.db, ops, current.Telegram.BotToken, current.SMTP.Password); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = errorpages.RenderAll(s.cfg.ErrorPagesDir, ops.ErrorTipMessage)
	store.AddAudit(s.db, c.GetString("user"), "settings", "ops", "updated")
	c.JSON(http.StatusOK, settings.RedactOps(settings.LoadOps(s.db)))
}

func (s *Server) backup(c *gin.Context) {
	// Build in memory first: streaming straight to the ResponseWriter meant a
	// mid-archive failure left the client with a truncated ZIP under HTTP 200,
	// because the headers had already gone out.
	var buf bytes.Buffer
	if err := backup.WriteZip(&buf, s.db, s.cfg.TraefikDynamicDir); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "backup failed: " + err.Error()})
		return
	}
	store.AddAudit(s.db, c.GetString("user"), "backup", "control-plane", "zip")
	c.Header("Content-Disposition", `attachment; filename="`+backup.Filename()+`"`)
	c.Data(http.StatusOK, "application/zip", buf.Bytes())
}

func (s *Server) testNotification(c *gin.Context) {
	errs := notify.NotifyAll(settings.LoadOps(s.db), "The Gate notification test", "Notifications are configured and reachable.")
	if len(errs) > 0 {
		c.JSON(http.StatusBadGateway, gin.H{"ok": false, "errors": errs})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) traffic(c *gin.Context) {
	minutes, _ := strconv.Atoi(c.DefaultQuery("minutes", "60"))
	cacheKey := strconv.Itoa(minutes)
	s.trafficMu.Lock()
	if s.trafficCache.key == cacheKey && time.Since(s.trafficCache.at) < 20*time.Second && len(s.trafficCache.raw) > 0 {
		raw := s.trafficCache.raw
		s.trafficMu.Unlock()
		c.Data(http.StatusOK, "application/json", raw)
		return
	}
	s.trafficMu.Unlock()

	entries, err := s.logs.AccessEntries(20000)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	apps, err := store.ListApplications(s.db)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	payload := traffic.Analyze(apps, entries, s.geo, minutes)
	raw, err := json.Marshal(payload)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	s.trafficMu.Lock()
	s.trafficCache = trafficCacheEntry{key: cacheKey, at: time.Now(), raw: raw}
	s.trafficMu.Unlock()
	c.Data(http.StatusOK, "application/json", raw)
}
