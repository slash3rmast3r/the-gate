// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package api

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/overthecloud/the-gate/internal/geoip"
	"github.com/overthecloud/the-gate/internal/models"
	"github.com/overthecloud/the-gate/internal/store"
)

// edgeCheck is the unified Traefik forwardAuth entry (deny → geo → antibot → dnsbl → rules).
func (s *Server) edgeCheck(c *gin.Context) {
	s.runUnifiedEdgeCheck(c)
}

func (s *Server) runUnifiedEdgeCheck(c *gin.Context) {
	host := forwardedHost(c)
	ip := s.clientIPFromRequest(c)
	uri := firstNonEmpty(c.GetHeader("X-Forwarded-Uri"), c.GetHeader("X-Forwarded-URI"), c.Request.URL.RequestURI())
	method := strings.ToUpper(firstNonEmpty(c.GetHeader("X-Forwarded-Method"), c.Request.Method))
	ua := c.GetHeader("User-Agent")
	path, query := splitURI(uri)

	apps, rules, groups := s.cache.Snapshot()
	app := findAppForHost(apps, host)

	if blocked, msg := checkDenyCIDRs(ip, app, groups); blocked {
		c.Header("Content-Type", "text/plain")
		c.String(http.StatusForbidden, msg)
		return
	}

	if blocked, msg := checkGeoBlock(ip, app, s.geo); blocked {
		c.Header("Content-Type", "text/plain")
		c.String(http.StatusForbidden, msg)
		return
	}

	if blocked, html := checkAntibot(c, app, ip, s.cfg.SessionSecret); blocked {
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.Header("Cache-Control", "no-store")
		c.String(http.StatusForbidden, html)
		return
	}

	if blocked, msg, hdr := s.checkDNSBL(c.Request.Context(), ip, app); blocked {
		if hdr != "" {
			c.Header("X-Gate-DNSBL", hdr)
		}
		c.Header("Content-Type", "text/plain")
		c.String(http.StatusForbidden, msg)
		return
	}

	switch act, msg := s.evalSecurityRules(c, app, rules, host, uri, path, query, method, ip, ua); act {
	case "block":
		c.Header("Content-Type", "text/plain")
		c.String(http.StatusForbidden, msg)
		return
	case "allow", "log", "none":
		c.Status(http.StatusOK)
		return
	}
}

func findAppForHost(apps []models.Application, host string) *models.Application {
	for i := range apps {
		a := &apps[i]
		if !a.Enabled {
			continue
		}
		if hostMatchesApp(*a, host) {
			return a
		}
	}
	return nil
}

func denyCIDRsForApp(a *models.Application, groups map[string]models.IPGroup) []string {
	if a == nil {
		return nil
	}
	var out []string
	if a.DenyGroupID != "" {
		if g, ok := groups[a.DenyGroupID]; ok && strings.EqualFold(g.Kind, "deny") {
			out = append(out, splitCSV(g.CIDRs)...)
		}
	}
	return out
}

func checkDenyCIDRs(ip string, app *models.Application, groups map[string]models.IPGroup) (bool, string) {
	cidrs := denyCIDRsForApp(app, groups)
	if len(cidrs) == 0 {
		return false, ""
	}
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return false, ""
	}
	for _, cidr := range cidrs {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			if host, _, err2 := net.SplitHostPort(cidr); err2 == nil {
				if parsed.Equal(net.ParseIP(host)) {
					return true, "ip denied"
				}
			}
			if strings.EqualFold(cidr, ip) {
				return true, "ip denied"
			}
			continue
		}
		if network.Contains(parsed) {
			return true, "ip denied"
		}
	}
	return false, ""
}

// checkGeoBlock takes an already-open resolver: geoip2.Open mmaps the database
// and the previous per-request geoip.New never closed it, leaking a file
// descriptor on every request to a geo-blocked application.
func checkGeoBlock(ip string, app *models.Application, resolver *geoip.Resolver) (bool, string) {
	if app == nil || resolver == nil {
		return false, ""
	}
	codes := parseCountryCodes(app.BlockedCountries)
	if len(codes) == 0 {
		return false, ""
	}
	iso := strings.ToUpper(resolver.Country(ip))
	if iso == "" || iso == "UNKNOWN" || iso == "LOCAL" || iso == "XX" {
		return false, ""
	}
	for _, code := range codes {
		if iso == code {
			return true, "country blocked"
		}
	}
	return false, ""
}

func checkAntibot(c *gin.Context, app *models.Application, ip, secret string) (bool, string) {
	if app == nil || !strings.EqualFold(strings.TrimSpace(app.AntibotMode), "js") {
		return false, ""
	}
	cookie, _ := c.Cookie(antibotCookie)
	if cookie != "" && verifyAntibotToken(cookie, ip, secret) {
		return false, ""
	}
	token := issueAntibotToken(ip, secret)
	html := fmt.Sprintf(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><title>The Gate — Browser check</title>
<meta name="viewport" content="width=device-width, initial-scale=1">
<style>
body{font-family:system-ui,sans-serif;background:#0b1220;color:#e5e7eb;display:grid;place-items:center;min-height:100vh;margin:0}
.card{max-width:420px;padding:28px;border:1px solid #1f2937;border-radius:16px;background:#111827}
h1{font-size:1.2rem;margin:0 0 8px}p{color:#9ca3af;margin:0 0 16px;line-height:1.5}
</style></head><body><div class="card">
<h1>Checking your browser</h1>
<p>Please wait a moment while The Gate verifies you are not an automated client.</p>
</div>
<script>
document.cookie = %q;
setTimeout(function(){ location.reload(); }, 1200);
</script></body></html>`, antibotCookie+"="+token+"; Path=/; Max-Age=86400; Secure; SameSite=Lax")
	return true, html
}

func (s *Server) checkDNSBL(ctx context.Context, ip string, app *models.Application) (blocked bool, msg, note string) {
	if app == nil || !app.DNSBLEnabled {
		return false, "", ""
	}
	parsed := net.ParseIP(ip)
	if parsed == nil || parsed.IsLoopback() || parsed.IsPrivate() {
		return false, "", ""
	}
	// Cached verdict: avoids a DNS round-trip (and a settings read) per request.
	if listed, ok := s.dnsbl.get(ip); ok {
		if listed {
			return true, "blocked by dnsbl", "cached"
		}
		return false, "", "cached"
	}
	zones := splitCSV(s.dnsblZones())
	if len(zones) == 0 {
		return false, "", ""
	}
	resolver := net.DefaultResolver
	queryCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()

	if v4 := parsed.To4(); v4 != nil {
		rev := fmt.Sprintf("%d.%d.%d.%d", v4[3], v4[2], v4[1], v4[0])
		for _, zone := range zones {
			zone = strings.TrimSpace(strings.ToLower(zone))
			if zone == "" {
				continue
			}
			q := rev + "." + zone
			addrs, err := resolver.LookupHost(queryCtx, q)
			if err != nil || len(addrs) == 0 {
				continue
			}
			s.dnsbl.set(ip, true)
			return true, "blocked by dnsbl", "ipv4"
		}
		s.dnsbl.set(ip, false)
		return false, "", ""
	}

	// IPv6: nibble-reversed query (same pattern as IPv4 octet reversal + zone suffix)
	rev6 := ipv6NibbleReversed(parsed)
	if rev6 == "" {
		return false, "", "ipv6-no-reverse"
	}
	for _, zone := range zones {
		zone = strings.TrimSpace(strings.ToLower(zone))
		if zone == "" {
			continue
		}
		q := rev6 + "." + zone
		addrs, err := resolver.LookupHost(queryCtx, q)
		if err != nil || len(addrs) == 0 {
			continue
		}
		s.dnsbl.set(ip, true)
		return true, "blocked by dnsbl", "ipv6"
	}
	s.dnsbl.set(ip, false)
	return false, "", "ipv6-checked"
}

func ipv6NibbleReversed(ip net.IP) string {
	ip = ip.To16()
	if ip == nil || ip.To4() != nil {
		return ""
	}
	parts := make([]string, 0, 32)
	for i := len(ip) - 1; i >= 0; i-- {
		v := ip[i]
		parts = append(parts, fmt.Sprintf("%x", v&0x0f), fmt.Sprintf("%x", v>>4))
	}
	return strings.Join(parts, ".")
}

func (s *Server) evalSecurityRules(c *gin.Context, app *models.Application, rules []models.SecurityRule, host, uri, path, query, method, ip, ua string) (action, msg string) {
	if len(rules) == 0 {
		return "none", ""
	}
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		scope := strings.ToLower(r.Scope)
		if scope == "global" || scope == "" {
		} else if scope == "app" {
			if app == nil || r.AppID == "" || r.AppID != app.ID.String() {
				continue
			}
		} else {
			continue
		}
		if !ruleMatches(r, host, uri, path, query, method, ip, ua, c) {
			continue
		}
		// Buffered: a synchronous UPDATE here turned every matched request
		// into a database write (see internal/hitcounter).
		s.hits.Inc(r.ID.String())
		switch strings.ToLower(r.Action) {
		case "allow":
			return "allow", ""
		case "log":
			detail := method + " " + uri + " ip=" + ip
			store.AddAudit(s.db, "rules", "security-rule-log", r.Name, detail)
			return "log", ""
		default:
			return "block", "blocked by security rule"
		}
	}
	return "none", ""
}
