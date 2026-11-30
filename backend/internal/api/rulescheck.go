// Copyright (c) 2026 Carlo Savino — Over The Cloud — https://overthecloud.it
// SPDX-License-Identifier: MIT

package api

import (
	"net"
	"net/http"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/overthecloud/the-gate/internal/models"
)

// rulesCheck is Traefik forwardAuth for Cloudflare-like security rules (legacy endpoint).
func (s *Server) rulesCheck(c *gin.Context) {
	host := forwardedHost(c)
	uri := firstNonEmpty(c.GetHeader("X-Forwarded-Uri"), c.GetHeader("X-Forwarded-URI"), c.Request.URL.RequestURI())
	method := strings.ToUpper(firstNonEmpty(c.GetHeader("X-Forwarded-Method"), c.Request.Method))
	ip := clientIPFromRequest(c)
	ua := c.GetHeader("User-Agent")
	path, query := splitURI(uri)

	apps, rules, _ := s.cache.Snapshot()
	app := findAppForHost(apps, host)

	switch act, msg := evalSecurityRules(s.db, c, app, rules, host, uri, path, query, method, ip, ua); act {
	case "block":
		c.Header("Content-Type", "text/plain")
		c.String(http.StatusForbidden, msg)
		return
	default:
		c.Status(http.StatusOK)
	}
}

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
		re, err := regexp.Compile("(?i)" + want)
		if err != nil {
			return false
		}
		return re.MatchString(hay)
	default:
		return false
	}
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

func clientIPFromRequest(c *gin.Context) string {
	for _, h := range []string{"X-Real-Ip", "X-Forwarded-For", "Cf-Connecting-Ip"} {
		v := strings.TrimSpace(c.GetHeader(h))
		if v == "" {
			continue
		}
		if h == "X-Forwarded-For" {
			parts := strings.Split(v, ",")
			v = strings.TrimSpace(parts[0])
		}
		if host, _, err := net.SplitHostPort(v); err == nil {
			return host
		}
		return v
	}
	ip, _, _ := net.SplitHostPort(c.Request.RemoteAddr)
	if ip != "" {
		return ip
	}
	return c.Request.RemoteAddr
}