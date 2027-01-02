// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package api

import (
	"net"
	"regexp"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/overthecloud/the-gate/internal/models"
)

func hostMatchesApp(a models.Application, host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	if strings.EqualFold(a.Host, host) {
		return true
	}
	for _, h := range splitCSV(a.ExtraHosts) {
		if strings.EqualFold(h, host) {
			return true
		}
	}
	mode := strings.ToLower(strings.TrimSpace(a.WWWRedirect))
	if mode == "force_www" || mode == "force_apex" {
		h := strings.ToLower(strings.TrimSpace(a.Host))
		if strings.HasPrefix(h, "www.") && strings.TrimPrefix(h, "www.") == host {
			return true
		}
		if !strings.HasPrefix(h, "www.") && ("www."+h) == host {
			return true
		}
	}
	return false
}

func ruleMatches(r models.SecurityRule, host, uri, path, query, method, ip, ua string, c *gin.Context) bool {
	hay := ""
	switch strings.ToLower(r.Field) {
	case "uri":
		hay = uri
	case "path":
		hay = path
	case "query":
		hay = query
	case "method":
		hay = method
	case "host":
		hay = host
	case "ip":
		hay = ip
	case "user_agent", "user-agent", "ua":
		hay = ua
	case "header":
		name := strings.TrimSpace(r.HeaderName)
		if name == "" {
			return false
		}
		hay = c.GetHeader(name)
		if hay == "" {
			hay = c.Request.Header.Get(name)
		}
	default:
		return false
	}
	return matchOperator(r.Operator, hay, r.Value)
}

func matchOperator(op, hay, want string) bool {
	op = strings.ToLower(strings.TrimSpace(op))
	switch op {
	case "eq", "equals", "=":
		return strings.EqualFold(hay, want)
	case "contains":
		return strings.Contains(strings.ToLower(hay), strings.ToLower(want))
	case "starts_with", "prefix":
		return strings.HasPrefix(strings.ToLower(hay), strings.ToLower(want))
	case "ends_with", "suffix":
		return strings.HasSuffix(strings.ToLower(hay), strings.ToLower(want))
	case "in":
		for _, p := range splitCSV(want) {
			if strings.EqualFold(hay, p) {
				return true
			}
		}
		return false
	case "regex", "matches":
		re := compiledRegex(want)
		if re == nil {
			return false
		}
		return re.MatchString(hay)
	default:
		return false
	}
}

// regexCache memoises compiled security-rule patterns. Patterns are validated
// on write and Go's RE2 engine has no catastrophic backtracking, so the only
// cost being avoided here is recompiling the same expression on every request.
var regexCache sync.Map // string -> *regexp.Regexp (nil marker for invalid)

func compiledRegex(pattern string) *regexp.Regexp {
	if v, ok := regexCache.Load(pattern); ok {
		re, _ := v.(*regexp.Regexp)
		return re
	}
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		regexCache.Store(pattern, (*regexp.Regexp)(nil))
		return nil
	}
	regexCache.Store(pattern, re)
	return re
}

func splitURI(uri string) (path, query string) {
	if i := strings.Index(uri, "?"); i >= 0 {
		return uri[:i], uri[i+1:]
	}
	return uri, ""
}

func splitCSV(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t' || r == ';'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func forwardedHost(c *gin.Context) string {
	host := firstNonEmpty(c.GetHeader("X-Forwarded-Host"), c.Request.Host)
	if i := strings.Index(host, ":"); i > 0 {
		host = host[:i]
	}
	return strings.ToLower(strings.TrimSpace(host))
}

// clientIPFromRequest resolves the real client IP for edge decisions.
//
// Security: client-supplied forwarded headers must never win. Traefik calls
// /internal/check with trustForwardHeader disabled, so it overwrites
// X-Forwarded-For with the real peer; the last element of that list is the
// address Traefik actually saw. X-Real-Ip and Cf-Connecting-Ip are only
// honoured when the request demonstrably came through a configured trusted
// proxy, otherwise anyone could spoof them to bypass deny groups, geo-block,
// DNSBL and ip-scoped security rules.
func (s *Server) clientIPFromRequest(c *gin.Context) string {
	peer := peerIP(c)
	xff := lastForwardedFor(c.GetHeader("X-Forwarded-For"))

	// The hop that reached us: a trusted edge (Traefik) rewrites XFF, so the
	// last XFF element is the untrusted client it saw.
	candidate := xff
	if candidate == "" {
		candidate = peer
	}

	if s.cfg.RealIPHeader != "" && s.trustedProxy(peer) {
		if v := normalizeIP(firstForwardedFor(c.GetHeader(s.cfg.RealIPHeader))); v != "" {
			return v
		}
	}
	return candidate
}

// trustedProxy reports whether addr sits in GATE_TRUSTED_PROXIES.
func (s *Server) trustedProxy(addr string) bool {
	ip := net.ParseIP(addr)
	if ip == nil {
		return false
	}
	for _, n := range s.trustedNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func peerIP(c *gin.Context) string {
	if ip, _, err := net.SplitHostPort(c.Request.RemoteAddr); err == nil {
		return ip
	}
	return strings.TrimSpace(c.Request.RemoteAddr)
}

// lastForwardedFor returns the right-most entry, i.e. the peer seen by the
// proxy that rewrote the header — the only element a client cannot forge.
func lastForwardedFor(raw string) string {
	parts := strings.Split(raw, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		if v := normalizeIP(parts[i]); v != "" {
			return v
		}
	}
	return ""
}

func firstForwardedFor(raw string) string {
	for _, p := range strings.Split(raw, ",") {
		if v := normalizeIP(p); v != "" {
			return v
		}
	}
	return ""
}

// normalizeIP trims, strips an optional port and rejects anything that is not
// a valid address, so a forged header cannot inject arbitrary strings into
// CIDR checks or audit records.
func normalizeIP(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(v); err == nil {
		v = host
	}
	v = strings.Trim(v, "[]")
	if net.ParseIP(v) == nil {
		return ""
	}
	return v
}
