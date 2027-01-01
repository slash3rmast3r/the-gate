// Copyright (c) 2026 Carlo Savino — Over The Cloud — https://overthecloud.it
// SPDX-License-Identifier: MIT

package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/overthecloud/the-gate/internal/appcache"
	"github.com/overthecloud/the-gate/internal/applogs"
	"github.com/overthecloud/the-gate/internal/authz"
	"github.com/overthecloud/the-gate/internal/config"
	"github.com/overthecloud/the-gate/internal/crowdsec"
	"github.com/overthecloud/the-gate/internal/geoip"
	"github.com/overthecloud/the-gate/internal/hitcounter"
	"github.com/overthecloud/the-gate/internal/models"
	"github.com/overthecloud/the-gate/internal/notify"
	"github.com/overthecloud/the-gate/internal/protections"
	"github.com/overthecloud/the-gate/internal/retention"
	"github.com/overthecloud/the-gate/internal/settings"
	"github.com/overthecloud/the-gate/internal/store"
	"github.com/overthecloud/the-gate/internal/traefiksync"
	"gorm.io/gorm"
)

type Server struct {
	cfg    config.Config
	db     *gorm.DB
	syncer *traefiksync.Syncer
	cs     *crowdsec.Client
	bf     *authz.BruteForce
	oidc   *authz.OIDC
	logs   *applogs.Reader
	cache  *appcache.Cache
	// geo is opened once: geoip2.Open mmaps the database, so building a
	// resolver per request leaked a file descriptor on every hit.
	geo         *geoip.Resolver
	trustedNets []*net.IPNet
	hits        *hitcounter.Counter
	dnsbl       *dnsblCache

	trafficMu    sync.Mutex
	trafficCache trafficCacheEntry
}

type trafficCacheEntry struct {
	key string
	at  time.Time
	raw []byte
}

func newCrowdSecClient(cfg config.Config) *crowdsec.Client {
	// Reads use the bouncer API key; writes need machine JWT (not the bouncer key).
	key := cfg.BouncerKey
	if cfg.CrowdsecLAPIKey != "" {
		key = cfg.CrowdsecLAPIKey
	}
	cs := crowdsec.New(cfg.CrowdsecLAPI, key)
	login, pass := cfg.CrowdsecMachineID, cfg.CrowdsecMachinePassword
	if login == "" || pass == "" {
		if l, p, err := crowdsec.LoadMachineCredentials(cfg.CrowdsecCredentialsFile); err == nil {
			login, pass = l, p
		}
	}
	if login != "" && pass != "" {
		cs.WithMachine(login, pass)
	}
	return cs
}

func NewRouter(cfg config.Config, db *gorm.DB, syncer *traefiksync.Syncer) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	s := &Server{
		cfg:         cfg,
		db:          db,
		syncer:      syncer,
		cs:          newCrowdSecClient(cfg),
		bf:          authz.NewBruteForce(db, 5, 15*time.Minute, 15*time.Minute),
		oidc:        authz.NewOIDC(cfg),
		logs:        applogs.New(cfg.LogDir),
		cache:       appcache.New(),
		geo:         geoip.New(cfg.GeoIPDBPath),
		trustedNets: cfg.TrustedProxyNets(),
		hits:        hitcounter.New(),
		dnsbl:       newDNSBLCache(),
	}
	_ = s.cache.Refresh(db)
	r := gin.New()
	r.Use(gin.Recovery(), gin.Logger())

	// Only declared proxies may set forwarded client-IP headers; with an empty
	// list gin falls back to the peer address instead of trusting everyone.
	if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		log.Printf("trusted proxies: %v — falling back to peer address", err)
		_ = r.SetTrustedProxies(nil)
	}

	storeCookie := cookie.NewStore([]byte(cfg.SessionSecret))
	storeCookie.Options(sessions.Options{
		Path:     "/",
		MaxAge:   86400 * 7,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
	r.Use(sessions.Sessions("gate_session", storeCookie))

	r.GET("/api/health", s.health)
	r.GET("/api/version", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"name":      "The Gate",
			"version":   Version,
			"author":    "Carlo Savino",
			"company":   "Over The Cloud",
			"website":   "https://overthecloud.it",
			"license":   "MIT",
			"copyright": "Copyright (c) 2026 Carlo Savino — Over The Cloud — https://overthecloud.it",
		})
	})
	r.GET("/api/auth/options", s.authOptions)
	// Internal Traefik forwardAuth (docker network only; gate-api is not published).
	// Single unified entry — the former per-feature endpoints (geo/rules/antibot/
	// dnsbl) were superseded by /internal/check and have been removed.
	r.GET("/internal/check", s.edgeCheck)
	r.HEAD("/internal/check", s.edgeCheck)

	r.POST("/api/login", s.login)
	r.POST("/api/logout", s.logout)
	r.GET("/api/me", s.authRequired, s.me)
	r.GET("/api/auth/oidc/login", s.oidcLogin)
	r.GET("/api/auth/oidc/callback", s.oidcCallback)

	api := r.Group("/api")
	api.Use(s.authRequired)
	{
		api.GET("/applications", s.listApps)
		api.GET("/applications/:id", s.getApp)
		api.GET("/applications/:id/logs", s.appLogs)
		api.GET("/decisions", s.listDecisions)
		api.GET("/audit", s.listAudit)
		api.GET("/dashboard", s.dashboard)
		api.GET("/export", s.exportApps)
		api.GET("/settings", s.getSettings)
		api.GET("/ip-groups", s.listIPGroups)
		api.GET("/security-rules", s.listSecurityRules)
		api.GET("/certificates", s.listCertificates)
		api.GET("/traffic", s.traffic)
		api.GET("/errorpages", s.listErrorPages)
		api.GET("/errorpages/:code", s.getErrorPage)
		api.GET("/protections/status", s.protectionsStatus)

		writes := api.Group("")
		writes.Use(s.requireAdmin)
		writes.POST("/applications", s.createApp)
		writes.POST("/applications/bulk", s.bulkUpdateApps)
		writes.PUT("/applications/:id", s.updateApp)
		writes.DELETE("/applications/:id", s.deleteApp)
		writes.POST("/applications/:id/toggle", s.toggleApp)
		writes.POST("/applications/:id/defense", s.setDefenseMode)
		writes.DELETE("/decisions", s.deleteDecision)
		writes.POST("/sync", s.forceSync)
		writes.POST("/import", s.importApps)
		writes.PUT("/settings", s.putSettings)
		writes.POST("/backup", s.backup)
		writes.POST("/ip-groups", s.createIPGroup)
		writes.PUT("/ip-groups/:id", s.updateIPGroup)
		writes.DELETE("/ip-groups/:id", s.deleteIPGroup)
		writes.POST("/security-rules", s.createSecurityRule)
		writes.PUT("/security-rules/:id", s.updateSecurityRule)
		writes.DELETE("/security-rules/:id", s.deleteSecurityRule)
		writes.POST("/certificates/renew", s.renewCertificate)
		writes.POST("/notifications/test", s.testNotification)
		writes.POST("/errorpages/theme", s.applyErrorTheme)
		writes.PUT("/errorpages/:code", s.putErrorPage)
		writes.POST("/protections/waf-selftest", s.wafSelfTest)
		writes.POST("/protections/update-crowdsec", s.updateCrowdSec)
	}

	go s.autoUpdateLoop()
	go s.retentionLoop()
	go s.badBehaviorLoop()
	go s.hitFlushLoop()
	return r
}

// hitFlushLoop persists buffered security-rule hit counters.
func (s *Server) hitFlushLoop() {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for range t.C {
		for id, n := range s.hits.Drain() {
			store.AddSecurityRuleHits(s.db, id, n)
		}
	}
}

func (s *Server) autoUpdateLoop() {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	last := time.Time{}
	for range t.C {
		ops := settings.LoadOps(s.db)
		if !ops.AutoUpdateEnabled {
			continue
		}
		if ops.AutoUpdateHours < 1 {
			ops.AutoUpdateHours = s.cfg.AutoUpdateHours
		}
		if time.Since(last) < time.Duration(ops.AutoUpdateHours)*time.Hour {
			continue
		}
		last = time.Now()
		// The rule set updates with the sidecar image, so there is nothing to
		// download on a timer any more. What this loop does instead is check
		// that the WAF is still blocking — the failure the old CRS downloader
		// managed to cause and then report as a success.
		if results, err := protections.CheckWAF(context.Background(), s.cfg.WAFSidecars); err != nil {
			notify.NotifyAll(ops, "The Gate WAF self-test could not run", err.Error())
			store.AddAudit(s.db, "system", "waf-selftest", "modsecurity", err.Error())
		} else {
			msg := protections.SummariseWAF(results)
			for _, r := range results {
				if !r.OK {
					notify.NotifyAll(ops, "The Gate WAF self-test failed", msg)
					break
				}
			}
			store.AddAudit(s.db, "system", "waf-selftest", "modsecurity", msg)
		}
		// Without the socket the Hub is kept fresh outside the API (update-hub
		// script, CrowdSec restarts). Alerting "auto-update failed" every
		// cycle for a deliberate configuration trained people to ignore the
		// channel, so record it once per cycle in the audit and move on.
		if !protections.HubUpdateAvailable() {
			store.AddAudit(s.db, "system", "auto-update", "crowdsec", "skipped: "+protections.ErrHubUpdateUnavailable.Error())
		} else if msg, err := protections.UpdateCrowdSecHub(s.cfg.CrowdsecContainer); err != nil {
			notify.NotifyAll(ops, "The Gate auto-update failed", "CrowdSec Hub: "+err.Error())
			store.AddAudit(s.db, "system", "auto-update", "crowdsec", err.Error())
		} else {
			store.AddAudit(s.db, "system", "auto-update", "crowdsec", msg)
		}
		_ = s.resync()
	}
}

func (s *Server) retentionLoop() {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		ops := settings.LoadOps(s.db)
		_, _ = retention.PruneLogs(s.cfg.LogDir, ops.LogRetentionDays)
		_, _ = retention.PruneAudit(s.db, ops.LogRetentionDays)
		// Expired login lockouts are unbounded growth otherwise: every
		// distinct client IP that fails a login leaves a row behind.
		_, _ = retention.PruneLoginLockouts(s.db)
		<-t.C
	}
}

func (s *Server) health(c *gin.Context) {
	sqlDB, err := s.db.DB()
	if err != nil || sqlDB.Ping() != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "degraded", "db": "down"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "db": "up"})
}

func (s *Server) authOptions(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"local":          s.cfg.LocalAuthEnabled(),
		"oidc":           s.cfg.OIDCEnabled(),
		"auth_mode":      s.cfg.AuthMode,
		"authentik_apps": s.cfg.AuthentikForwardURL != "",
	})
}

func (s *Server) authRequired(c *gin.Context) {
	sess := sessions.Default(c)
	u := sess.Get("user")
	if u == nil || u == "" {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "login required"})
		return
	}
	user := u.(string)
	c.Set("user", user)
	if role := sess.Get("role"); role != nil {
		if rs, ok := role.(string); ok && rs != "" {
			c.Set("role", rs)
		}
	}
	if c.GetString("role") == "" && s.cfg.IsAdmin(user) {
		c.Set("role", "admin")
	}
	c.Next()
}

func (s *Server) requireAdmin(c *gin.Context) {
	role := c.GetString("role")
	if role == "" && s.cfg.IsAdmin(c.GetString("user")) {
		role = "admin"
	}
	if role == "admin" {
		c.Next()
		return
	}
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "admin role required"})
}

func clientKey(c *gin.Context) string {
	ip := c.ClientIP()
	return ip
}

func (s *Server) login(c *gin.Context) {
	if !s.cfg.LocalAuthEnabled() {
		c.JSON(http.StatusForbidden, gin.H{"error": "local login disabled — use Authentik SSO"})
		return
	}
	key := clientKey(c)
	if ok, wait := s.bf.Allowed(key); !ok {
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error": fmt.Sprintf("too many failed attempts — retry in %s", wait.Round(time.Second)),
		})
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.BindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	u, err := store.Authenticate(s.db, body.Username, body.Password)
	if err != nil {
		s.bf.Fail(key)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}
	s.bf.Success(key)
	sess := sessions.Default(c)
	sess.Set("user", u.Username)
	sess.Set("role", "admin")
	_ = sess.Save()
	store.AddAudit(s.db, u.Username, "login", "session", "local")
	c.JSON(http.StatusOK, gin.H{"username": u.Username, "role": "admin"})
}

func (s *Server) logout(c *gin.Context) {
	sess := sessions.Default(c)
	sess.Clear()
	_ = sess.Save()
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) me(c *gin.Context) {
	role := c.GetString("role")
	if role == "" {
		role = "viewer"
	}
	c.JSON(http.StatusOK, gin.H{"username": c.GetString("user"), "role": role})
}

func (s *Server) oidcLogin(c *gin.Context) {
	if !s.cfg.OIDCEnabled() {
		c.JSON(http.StatusNotFound, gin.H{"error": "OIDC not configured"})
		return
	}
	u, err := s.oidc.LoginURL()
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	c.Redirect(http.StatusFound, u)
}

func (s *Server) oidcCallback(c *gin.Context) {
	if !s.cfg.OIDCEnabled() {
		c.JSON(http.StatusNotFound, gin.H{"error": "OIDC not configured"})
		return
	}
	state := c.Query("state")
	code := c.Query("code")
	if code == "" || !s.oidc.ConsumeState(state) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid oauth state"})
		return
	}
	user, err := s.oidc.Exchange(c.Request.Context(), code)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
		return
	}
	sess := sessions.Default(c)
	sess.Set("user", user)
	role := "viewer"
	if s.cfg.IsAdmin(user) {
		role = "admin"
	}
	sess.Set("role", role)
	_ = sess.Save()
	store.AddAudit(s.db, user, "login", "session", "oidc:"+role)
	c.Redirect(http.StatusFound, "/")
}

func (s *Server) resync() error {
	if err := s.syncer.WriteBaseMiddlewares(); err != nil {
		return err
	}
	apps, err := store.ListApplications(s.db)
	if err != nil {
		return err
	}
	groups, _ := store.ListIPGroups(s.db)
	if err := s.syncer.SyncApplications(apps, groups); err != nil {
		return err
	}
	return s.cache.Refresh(s.db)
}

func (s *Server) mustResync(c *gin.Context) bool {
	if err := s.resync(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "saved but traefik sync failed: " + err.Error()})
		return false
	}
	return true
}

func redactList(apps []models.Application) []models.Application {
	out := make([]models.Application, len(apps))
	for i, a := range apps {
		out[i] = a.Redacted()
	}
	return out
}

func (s *Server) listApps(c *gin.Context) {
	apps, err := store.ListApplications(s.db)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, redactList(apps))
}

func (s *Server) getApp(c *gin.Context) {
	a, err := store.GetApplication(s.db, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	c.JSON(http.StatusOK, a.Redacted())
}

func (s *Server) createApp(c *gin.Context) {
	var a models.Application
	if err := c.BindJSON(&a); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	if err := validateApplication(&a); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := store.CreateApplication(s.db, &a); err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	if !s.mustResync(c) {
		return
	}
	store.AddAudit(s.db, c.GetString("user"), "create", a.Host, a.UpstreamURL)
	c.JSON(http.StatusCreated, a.Redacted())
}

func (s *Server) updateApp(c *gin.Context) {
	existing, err := store.GetApplication(s.db, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	var body models.Application
	if err := c.BindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	existing.Name = body.Name
	existing.Host = body.Host
	existing.UpstreamURL = body.UpstreamURL
	existing.Enabled = body.Enabled
	existing.WAFMode = body.WAFMode
	existing.RateLimit = body.RateLimit
	existing.TLSEnabled = body.TLSEnabled
	existing.PathPrefix = body.PathPrefix
	existing.AllowCIDRs = body.AllowCIDRs
	existing.AuthMode = body.AuthMode
	existing.BasicAuthUser = body.BasicAuthUser
	existing.BasicAuthRealm = body.BasicAuthRealm
	existing.CustomErrors = body.CustomErrors
	existing.Notes = body.Notes
	existing.DefenseMode = body.DefenseMode
	existing.HTTPFlood = body.HTTPFlood
	existing.BotProtect = body.BotProtect
	existing.Attacks = body.Attacks
	existing.AllowGroupID = body.AllowGroupID
	existing.DenyGroupID = body.DenyGroupID
	existing.BlockedCountries = body.BlockedCountries
	existing.ExtraHosts = body.ExtraHosts
	existing.AntibotMode = body.AntibotMode
	existing.DNSBLEnabled = body.DNSBLEnabled
	existing.WWWRedirect = body.WWWRedirect
	existing.RequestHeaders = body.RequestHeaders
	existing.ResponseHeaders = body.ResponseHeaders
	existing.WebsocketSticky = body.WebsocketSticky
	if body.BasicAuthPass != "" && body.BasicAuthPass != "********" {
		existing.BasicAuthPass = body.BasicAuthPass
	}
	if err := validateApplication(existing); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := store.UpdateApplication(s.db, existing); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !s.mustResync(c) {
		return
	}
	store.AddAudit(s.db, c.GetString("user"), "update", existing.Host, existing.UpstreamURL)
	c.JSON(http.StatusOK, existing.Redacted())
}

func (s *Server) deleteApp(c *gin.Context) {
	existing, err := store.GetApplication(s.db, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	if err := store.DeleteApplication(s.db, c.Param("id")); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !s.mustResync(c) {
		return
	}
	store.AddAudit(s.db, c.GetString("user"), "delete", existing.Host, "")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) appLogs(c *gin.Context) {
	a, err := store.GetApplication(s.db, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	kind := c.DefaultQuery("kind", "access") // access | error
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "200"))
	q := c.Query("q")
	entries, err := s.logs.ForHost(a.Host, kind, limit, q)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"application_id": a.ID,
		"host":           a.Host,
		"kind":           kind,
		"count":          len(entries),
		"entries":        entries,
	})
}

func (s *Server) toggleApp(c *gin.Context) {
	existing, err := store.GetApplication(s.db, c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	existing.Enabled = !existing.Enabled
	if err := store.UpdateApplication(s.db, existing); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !s.mustResync(c) {
		return
	}
	store.AddAudit(s.db, c.GetString("user"), "toggle", existing.Host, boolStr(existing.Enabled))
	c.JSON(http.StatusOK, existing.Redacted())
}

func (s *Server) listDecisions(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "0"))
	d, err := s.cs.Decisions(limit)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"decisions": []any{}, "warning": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"decisions": d})
}

func (s *Server) listAudit(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	actor := c.Query("actor")
	action := c.Query("action")
	rows, err := store.ListAudit(s.db, limit, offset, actor, action)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, rows)
}

func (s *Server) dashboard(c *gin.Context) {
	apps, _ := store.ListApplications(s.db)
	enabled := 0
	for _, a := range apps {
		if a.Enabled {
			enabled++
		}
	}
	dec, _ := s.cs.Decisions(0)
	c.JSON(http.StatusOK, gin.H{
		"applications_total":   len(apps),
		"applications_enabled": enabled,
		"active_decisions":     len(dec),
		"product":              "The Gate",
		"version":              Version,
		"author":               "Carlo Savino",
		"company":              "Over The Cloud",
		"website":              "https://overthecloud.it",
		"license":              "MIT",
		"copyright":            "Copyright (c) 2026 Carlo Savino — Over The Cloud — https://overthecloud.it",
		"oidc_enabled":         s.cfg.OIDCEnabled(),
	})
}

func (s *Server) forceSync(c *gin.Context) {
	if !s.mustResync(c) {
		return
	}
	apps, _ := store.ListApplications(s.db)
	written := 0
	for _, a := range apps {
		if a.Enabled {
			written++
		}
	}
	store.AddAudit(s.db, c.GetString("user"), "sync", "traefik", "ok")
	c.JSON(http.StatusOK, gin.H{
		"ok":      true,
		"written": written,
		"message": fmt.Sprintf("Traefik config synced (%d enabled application(s)).", written),
	})
}

func (s *Server) exportApps(c *gin.Context) {
	apps, err := store.ListApplications(s.db)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Header("Content-Disposition", "attachment; filename=the-gate-apps.json")
	c.JSON(http.StatusOK, redactList(apps))
}

type importAppPayload struct {
	models.Application
	HTTPFlood  *bool `json:"http_flood"`
	BotProtect *bool `json:"bot_protect"`
	Attacks    *bool `json:"attacks"`
}

func (s *Server) importApps(c *gin.Context) {
	var apps []importAppPayload
	if err := c.BindJSON(&apps); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected JSON array of applications"})
		return
	}
	created := 0
	var skipped []gin.H
	for _, src := range apps {
		a := src.Application
		a.ID = uuid.Nil
		// Same validation as create/update: an import must not be able to
		// store an application the other endpoints would have rejected.
		if err := validateApplication(&a); err != nil {
			skipped = append(skipped, gin.H{"name": src.Name, "host": src.Host, "reason": err.Error()})
			continue
		}
		if src.HTTPFlood != nil {
			a.HTTPFlood = *src.HTTPFlood
		}
		if src.BotProtect != nil {
			a.BotProtect = *src.BotProtect
		}
		if src.Attacks != nil {
			a.Attacks = *src.Attacks
		}
		if a.BasicAuthPass == "********" {
			a.BasicAuthPass = ""
		}
		explicitDefense := src.HTTPFlood != nil || src.BotProtect != nil || src.Attacks != nil
		var err error
		if explicitDefense {
			err = store.CreateApplicationImport(s.db, &a)
		} else {
			err = store.CreateApplication(s.db, &a)
		}
		if err != nil {
			skipped = append(skipped, gin.H{"name": src.Name, "host": src.Host, "reason": err.Error()})
			continue
		}
		created++
	}
	if !s.mustResync(c) {
		return
	}
	store.AddAudit(s.db, c.GetString("user"), "import", "applications", fmt.Sprintf("%d", created))
	c.JSON(http.StatusOK, gin.H{"imported": created, "skipped": skipped})
}

// wafSelfTest asks every ModSecurity profile to prove it still blocks, rather
// than reporting a version number and trusting it. The CRS rule set is no
// longer updated from here: it arrives with the sidecar image.
func (s *Server) wafSelfTest(c *gin.Context) {
	results, err := protections.CheckWAF(c.Request.Context(), s.cfg.WAFSidecars)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	msg := protections.SummariseWAF(results)
	store.AddAudit(s.db, c.GetString("user"), "waf-selftest", "modsecurity", msg)

	allOK := true
	for _, r := range results {
		if !r.OK {
			allOK = false
			break
		}
	}
	// A WAF that no longer blocks is a successful test with a failing result,
	// not a server error: the caller gets the per-profile detail either way.
	c.JSON(http.StatusOK, gin.H{"ok": allOK, "message": msg, "profiles": results})
}

func (s *Server) updateCrowdSec(c *gin.Context) {
	msg, err := protections.UpdateCrowdSecHub(s.cfg.CrowdsecContainer)
	if errors.Is(err, protections.ErrHubUpdateUnavailable) {
		// Not a server fault: this deployment is configured without it.
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "detail": msg})
		return
	}
	store.AddAudit(s.db, c.GetString("user"), "update-crowdsec", "hub", msg)
	c.JSON(http.StatusOK, gin.H{"ok": true, "message": msg})
}

func (s *Server) protectionsStatus(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"waf_engine":            "owasp/modsecurity-crs (sidecar)",
		"waf_sidecars":          s.cfg.WAFSidecars,
		"crowdsec_container":    s.cfg.CrowdsecContainer,
		"hub_update_via_api":    protections.HubUpdateAvailable(),
		"auto_update":           s.cfg.AutoUpdateProtections,
		"auto_update_hours":     s.cfg.AutoUpdateHours,
		"authentik_forward_url": s.cfg.AuthentikForwardURL,
		"oidc_admin":            s.cfg.OIDCEnabled(),
	})
}

func boolStr(b bool) string {
	if b {
		return "enabled"
	}
	return "disabled"
}
