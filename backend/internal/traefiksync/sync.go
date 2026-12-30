package traefiksync

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/overthecloud/the-gate/internal/models"
	"golang.org/x/crypto/bcrypt"
	"gopkg.in/yaml.v3"
)

type Syncer struct {
	dir                 string
	bouncerKey          string
	authentikForwardURL string
}

func New(dir, bouncerKey, authentikForwardURL string) *Syncer {
	return &Syncer{dir: dir, bouncerKey: bouncerKey, authentikForwardURL: authentikForwardURL}
}

func (s *Syncer) WriteBaseMiddlewares() error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	tplPath := filepath.Join(s.dir, "middlewares.yml.template")
	outPath := filepath.Join(s.dir, "middlewares.yml")
	raw, err := os.ReadFile(tplPath)
	if err != nil {
		raw = []byte(minimalMiddlewares)
	}
	out := strings.ReplaceAll(string(raw), "${BOUNCER_KEY_TRAEFIK}", s.bouncerKey)
	out = strings.ReplaceAll(out, "${AUTHENTIK_FORWARD_URL}", s.authentikForwardURL)
	return os.WriteFile(outPath, []byte(out), 0o644)
}

func (s *Syncer) SyncApplications(apps []models.Application, groupSets ...[]models.IPGroup) error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	groups := map[string]models.IPGroup{}
	for _, set := range groupSets {
		for _, g := range set {
			groups[g.ID.String()] = g
		}
	}
	entries, _ := os.ReadDir(s.dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "app-") && strings.HasSuffix(e.Name(), ".yml") {
			_ = os.Remove(filepath.Join(s.dir, e.Name()))
		}
	}

	for _, a := range apps {
		if !a.Enabled {
			continue
		}
		if err := s.writeApp(a, groups); err != nil {
			return err
		}
	}
	return nil
}

func routerName(a models.Application) string {
	id := strings.ReplaceAll(a.ID.String(), "-", "")
	if id == "" {
		id = sanitize(a.Host)
	}
	return "app-" + id
}

func (s *Syncer) writeApp(a models.Application, groups map[string]models.IPGroup) error {
	name := routerName(a)
	allowName := name + "-allowlist"
	basicName := name + "-basicauth"
	headersName := name + "-headers"
	redirName := name + "-wwwredir"
	localMW := map[string]any{}

	cidrs := parseCIDRs(a.AllowCIDRs)
	if a.AllowGroupID != "" {
		if g, ok := groups[a.AllowGroupID]; ok && strings.EqualFold(g.Kind, "allow") {
			cidrs = append(cidrs, parseCIDRs(g.CIDRs)...)
		}
	}
	mws := middlewaresFor(a, allowName, basicName, len(cidrs) > 0)

	if len(cidrs) > 0 {
		localMW[allowName] = map[string]any{
			"ipAllowList": map[string]any{"sourceRange": cidrs},
		}
	}
	if strings.EqualFold(a.AuthMode, "basic") && a.BasicAuthUser != "" && a.BasicAuthPass != "" && a.BasicAuthPass != "********" {
		hash, err := bcrypt.GenerateFromPassword([]byte(a.BasicAuthPass), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		realm := a.BasicAuthRealm
		if realm == "" {
			realm = "The Gate"
		}
		localMW[basicName] = map[string]any{
			"basicAuth": map[string]any{
				"users":        []string{fmt.Sprintf("%s:%s", a.BasicAuthUser, string(hash))},
				"realm":        realm,
				"removeHeader": true,
			},
		}
	}
	if reqH, resH := parseHeaderMap(a.RequestHeaders), parseHeaderMap(a.ResponseHeaders); len(reqH) > 0 || len(resH) > 0 {
		hdr := map[string]any{}
		if len(reqH) > 0 {
			hdr["customRequestHeaders"] = reqH
		}
		if len(resH) > 0 {
			hdr["customResponseHeaders"] = resH
		}
		localMW[headersName] = map[string]any{"headers": hdr}
		mws = appendUnique(mws, headersName+"@file")
	}

	serviceHosts, redirectFrom, redirectTo := wwwPlan(a.Host, a.WWWRedirect)
	for _, h := range parseCSV(a.ExtraHosts) {
		h = strings.ToLower(strings.TrimSpace(h))
		if h == "" {
			continue
		}
		serviceHosts = appendUnique(serviceHosts, h)
	}

	hostRules := make([]string, 0, len(serviceHosts))
	for _, h := range serviceHosts {
		hostRules = append(hostRules, fmt.Sprintf("Host(`%s`)", h))
	}
	rule := strings.Join(hostRules, " || ")
	if len(hostRules) > 1 {
		rule = "(" + rule + ")"
	}
	prefix := strings.TrimSpace(a.PathPrefix)
	if prefix != "" && prefix != "/" {
		rule = fmt.Sprintf("%s && PathPrefix(`%s`)", rule, prefix)
	}

	router := map[string]any{
		"rule":        rule,
		"entryPoints": []string{"websecure"},
		"middlewares": mws,
		"service":     name,
	}
	if a.TLSEnabled {
		router["tls"] = map[string]any{"certResolver": "le"}
	} else {
		router["tls"] = map[string]any{}
	}

	routers := map[string]any{name: router}
	if redirectFrom != "" && redirectTo != "" {
		localMW[redirName] = map[string]any{
			"redirectRegex": map[string]any{
				"regex":       "^https?://[^/]+(.*)$",
				"replacement": "https://" + redirectTo + "${1}",
				"permanent":   true,
			},
		}
		redirRouter := map[string]any{
			"rule":        fmt.Sprintf("Host(`%s`)", redirectFrom),
			"entryPoints": []string{"websecure"},
			"middlewares": []string{redirName + "@file"},
			"service":     name, // unused after redirect, but required by Traefik
		}
		if a.TLSEnabled {
			redirRouter["tls"] = map[string]any{"certResolver": "le"}
		} else {
			redirRouter["tls"] = map[string]any{}
		}
		routers[name+"-wwwredir"] = redirRouter
	}

	lb := map[string]any{
		"servers": []map[string]string{
			{"url": a.UpstreamURL},
		},
		"passHostHeader": true,
	}
	if a.WebsocketSticky {
		lb["sticky"] = map[string]any{
			"cookie": map[string]any{
				"name":     "gate_ws",
				"httpOnly": true,
				"secure":   true,
				"sameSite": "lax",
			},
		}
	}

	httpBlock := map[string]any{
		"routers": routers,
		"services": map[string]any{
			name: map[string]any{"loadBalancer": lb},
		},
	}
	if len(localMW) > 0 {
		httpBlock["middlewares"] = localMW
	}

	doc := map[string]any{"http": httpBlock}
	b, err := yaml.Marshal(doc)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.dir, name+".yml"), b, 0o644)
}

// middlewaresFor builds the Traefik chain for an application.
//
// Order matters and is deliberate — Traefik runs middlewares in the listed
// order, so each one only sees what the ones before it let through, and the
// `errors` middleware only rewrites responses produced *after* itself:
//
//  1. secure-headers — outermost, so security headers are also present on
//     responses that never reach the upstream (blocks, rate limits, 5xx).
//  2. gate-errors    — must precede every middleware whose error pages we want
//     to brand. Previously it sat last, so 403s from gate-check/CrowdSec/Coraza
//     and 429s from the rate limiter bypassed the custom pages entirely.
//     Note: 401 is intentionally not intercepted (see middlewares template),
//     otherwise the basic-auth browser prompt would be replaced by an HTML page.
//  3. crowdsec       — cheapest rejection of already-banned IPs.
//  4. rate-limit     — sheds floods before any expensive work.
//  5. allowlist      — static CIDR filter.
//  6. basic/authentik auth — after flood control, so bcrypt and the SSO
//     round-trip are not reachable by an unauthenticated flood.
//  7. gate-check     — forwardAuth into the control plane (deny/geo/antibot/
//     dnsbl/rules); the handler no-ops features that are disabled.
//  8. coraza         — WAF body inspection, the most expensive step, last.
func middlewaresFor(a models.Application, allowName, basicName string, hasAllowlist bool) []string {
	var mws []string

	mws = append(mws, "secure-headers@file")
	if a.CustomErrors {
		mws = append(mws, "gate-errors@file")
	}

	mode := strings.ToLower(a.DefenseMode)
	if mode == "" {
		mode = "normal"
	}
	botProtect := a.BotProtect || mode == "under_attack"
	attacks := a.Attacks || mode == "under_attack"
	httpFlood := a.HTTPFlood || mode == "under_attack"

	if botProtect || strings.EqualFold(a.WAFMode, "crowdsec-only") || (attacks && mode == "under_attack") {
		mws = appendUnique(mws, "crowdsec@file")
	}

	if httpFlood {
		if mode == "under_attack" {
			mws = appendUnique(mws, "rate-limit-dos@file")
		} else {
			switch a.RateLimit {
			case "dos":
				mws = appendUnique(mws, "rate-limit-dos@file")
			case "strict":
				mws = appendUnique(mws, "rate-limit-strict@file")
			case "off", "":
			default:
				mws = appendUnique(mws, "rate-limit-soft@file")
			}
		}
	}

	if hasAllowlist {
		mws = appendUnique(mws, allowName+"@file")
	}

	switch strings.ToLower(a.AuthMode) {
	case "basic":
		if a.BasicAuthUser != "" && a.BasicAuthPass != "" && a.BasicAuthPass != "********" {
			mws = appendUnique(mws, basicName+"@file")
		}
	case "authentik", "forward-auth", "sso":
		mws = appendUnique(mws, "authentik-forward@file")
	}

	mws = appendUnique(mws, "gate-check@file")

	if attacks {
		switch mode {
		case "under_attack":
			mws = appendUnique(mws, "coraza-crs@file")
		case "audit":
			mws = appendUnique(mws, "coraza-audit@file")
		default:
			switch a.WAFMode {
			case "off", "crowdsec-only":
			case "light":
				mws = appendUnique(mws, "coraza-light@file")
			default:
				mws = appendUnique(mws, "coraza-crs@file")
			}
		}
	}
	return mws
}

func appendUnique(items []string, item string) []string {
	for _, existing := range items {
		if existing == item {
			return items
		}
	}
	return append(items, item)
}

// parseCSV splits a comma-separated list (hosts, zones, etc.).
func parseCSV(raw string) []string {
	return parseCIDRs(raw)
}

func parseCIDRs(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseHeaderMap(raw string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		idx := strings.Index(line, ":")
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:idx])
		v := strings.TrimSpace(line[idx+1:])
		if k != "" {
			out[k] = v
		}
	}
	return out
}

// wwwPlan returns service hosts plus optional redirect source/target.
func wwwPlan(host, mode string) (serviceHosts []string, redirectFrom, redirectTo string) {
	host = strings.ToLower(strings.TrimSpace(host))
	serviceHosts = []string{host}
	mode = strings.ToLower(strings.TrimSpace(mode))
	apex, www := apexAndWWW(host)
	if apex == "" || www == "" {
		return serviceHosts, "", ""
	}
	switch mode {
	case "force_www":
		serviceHosts = []string{www}
		if host != www {
			// configured as apex → redirect apex to www
			redirectFrom, redirectTo = apex, www
		} else {
			redirectFrom, redirectTo = apex, www
		}
	case "force_apex":
		serviceHosts = []string{apex}
		redirectFrom, redirectTo = www, apex
	}
	return serviceHosts, redirectFrom, redirectTo
}

func apexAndWWW(host string) (apex, www string) {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return "", ""
	}
	if strings.HasPrefix(host, "www.") {
		apex = strings.TrimPrefix(host, "www.")
		www = host
		return apex, www
	}
	// single-label hosts cannot form www pair usefully
	if !strings.Contains(host, ".") {
		return host, ""
	}
	return host, "www." + host
}

func sanitize(host string) string {
	h := strings.ToLower(host)
	h = strings.ReplaceAll(h, ".", "-")
	h = strings.ReplaceAll(h, "*", "star")
	h = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			return r
		}
		return '-'
	}, h)
	return h
}

const minimalMiddlewares = `
http:
  middlewares:
    secure-headers:
      headers:
        browserXssFilter: true
        contentTypeNosniff: true
        frameDeny: true
        stsSeconds: 31536000
    crowdsec:
      plugin:
        crowdsec:
          enabled: true
          crowdsecMode: stream
          crowdsecLapiScheme: http
          crowdsecLapiHost: crowdsec:8080
          crowdsecLapiKey: "${BOUNCER_KEY_TRAEFIK}"
          crowdsecAppsecEnabled: true
          crowdsecAppsecHost: crowdsec:7422
          updateIntervalSeconds: 60
    authentik-forward:
      forwardAuth:
        address: "${AUTHENTIK_FORWARD_URL}"
        trustForwardHeader: true
        authResponseHeaders:
          - X-authentik-username
          - X-authentik-groups
          - X-authentik-email
          - X-authentik-name
          - X-authentik-uid
    gate-check:
      forwardAuth:
        # trustForwardHeader MUST stay false: with it enabled Traefik forwards
        # client-supplied X-Forwarded-* headers, letting anyone spoof their IP
        # and bypass deny groups, geo-block, DNSBL and ip-scoped rules.
        address: "http://gate-api:8080/internal/check"
    gate-errors:
      errors:
        status:
          # 401 is intentionally absent: intercepting it would replace the
          # basic-auth browser prompt with an HTML page.
          - "403"
          - "404"
          - "429"
          - "500"
          - "502"
          - "503"
        service: gate-errorpages
        query: "/{status}.html"
    coraza-crs:
      plugin:
        coraza:
          directives:
            - SecRuleEngine On
            - Include /etc/coraza/crs-setup.conf
            - Include /etc/coraza/rules/*.conf
    coraza-light:
      plugin:
        coraza:
          directives:
            - SecRuleEngine On
            - SecRequestBodyAccess Off
            - Include /etc/coraza/crs-setup.conf
            - Include /etc/coraza/rules/*.conf
    coraza-audit:
      plugin:
        coraza:
          directives:
            - SecRuleEngine DetectionOnly
            - SecRequestBodyAccess On
            - SecResponseBodyAccess Off
            - Include /etc/coraza/crs-setup.conf
            - Include /etc/coraza/rules/*.conf
    rate-limit-soft:
      rateLimit:
        average: 100
        burst: 50
        period: 1s
    rate-limit-strict:
      rateLimit:
        average: 20
        burst: 10
        period: 1s
    rate-limit-dos:
      rateLimit:
        average: 5
        burst: 10
        period: 1s
  services:
    gate-errorpages:
      loadBalancer:
        servers:
          - url: "http://gate-errors:80"
`
