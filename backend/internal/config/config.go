package config

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Listen                  string
	DBURL                   string
	AdminUser               string
	AdminPassword           string
	SessionSecret           string
	TraefikDynamicDir       string
	BouncerKey              string
	CrowdsecLAPI            string
	CrowdsecLAPIKey         string // bouncer/API key for reading decisions
	CrowdsecMachineID       string // watcher login for write ops (delete/add)
	CrowdsecMachinePassword string
	CrowdsecCredentialsFile string // local_api_credentials.yaml path

	// Authentik / OIDC for Gate admin UI
	AuthMode         string // local | oidc | both
	OIDCIssuer       string
	OIDCClientID     string
	OIDCClientSecret string
	OIDCRedirectURL  string

	// Forward-auth URL for protecting applications (Authentik outpost)
	AuthentikForwardURL string

	// Protection feeds
	// WAFSidecars lists the ModSecurity profiles as "name=url" pairs. The rule
	// set is no longer a directory this process writes to: it ships inside the
	// sidecar image, and all gate-api does is probe these endpoints.
	WAFSidecars           string
	CrowdsecContainer     string
	AutoUpdateProtections bool
	AutoUpdateHours       int
	// PublicBaseURL is read from GATE_PUBLIC_URL (e.g.
	// https://gate.example.com:9444) and is intended for OIDC redirects, but
	// nothing consumes it yet: GATE_OIDC_REDIRECT_URL is configured in full.
	// Deliberately left undocumented in .env.example so operators do not set
	// it expecting an effect.
	PublicBaseURL   string
	LogDir          string // Traefik access/error logs
	ErrorPagesDir   string
	GeoIPDBPath     string
	ACMEStoragePath string   // Traefik acme.json
	AdminUsers      []string // GATE_ADMIN_USERS comma list; OIDC admin role

	// TrustedProxies lists CIDRs allowed to set forwarded client-IP headers.
	// Everything else is treated as a potentially hostile client: the peer
	// address wins over any X-Forwarded-* value it sends.
	TrustedProxies []string
	// RealIPHeader is only honoured when the request reaches us through a
	// trusted proxy (e.g. "Cf-Connecting-Ip" behind Cloudflare). Empty = off.
	RealIPHeader string
}

func FromEnv() Config {
	dbURL := strings.TrimSpace(os.Getenv("GATE_DB_URL"))
	if dbURL == "" {
		user := getenv("POSTGRES_USER", "gate")
		pass := mustEnv("POSTGRES_PASSWORD")
		host := getenv("POSTGRES_HOST", "postgres")
		name := getenv("POSTGRES_DB", "gate")
		u := &url.URL{
			Scheme:   "postgres",
			User:     url.UserPassword(user, pass),
			Host:     fmt.Sprintf("%s:5432", host),
			Path:     "/" + name,
			RawQuery: "sslmode=disable",
		}
		dbURL = u.String()
	}
	bouncer := mustEnv("BOUNCER_KEY_TRAEFIK")
	lapiKey := strings.TrimSpace(os.Getenv("CROWDSEC_LAPI_KEY"))
	if lapiKey == "" {
		lapiKey = strings.TrimSpace(os.Getenv("BOUNCER_KEY_API"))
	}
	if lapiKey == "" {
		lapiKey = bouncer
	}
	adminUser := getenv("GATE_ADMIN_USER", "admin")
	authMode := strings.ToLower(getenv("GATE_AUTH_MODE", "local"))
	if authMode != "local" && authMode != "oidc" && authMode != "both" {
		authMode = "local"
	}
	hours, _ := strconv.Atoi(getenv("GATE_AUTO_UPDATE_HOURS", "24"))
	if hours < 1 {
		hours = 24
	}
	return Config{
		Listen:                  getenv("GATE_LISTEN", ":8080"),
		DBURL:                   dbURL,
		AdminUser:               adminUser,
		AdminUsers:              parseAdminUsers(os.Getenv("GATE_ADMIN_USERS"), adminUser),
		AdminPassword:           mustEnv("GATE_ADMIN_PASSWORD"),
		SessionSecret:           mustEnv("GATE_SESSION_SECRET"),
		TraefikDynamicDir:       getenv("GATE_TRAEFIK_DYNAMIC_DIR", "/traefik-dynamic"),
		BouncerKey:              bouncer,
		CrowdsecLAPI:            getenv("CROWDSEC_LAPI", "http://crowdsec:8080"),
		CrowdsecLAPIKey:         lapiKey,
		CrowdsecMachineID:       getenv("CROWDSEC_MACHINE_ID", ""),
		CrowdsecMachinePassword: getenv("CROWDSEC_MACHINE_PASSWORD", ""),
		CrowdsecCredentialsFile: getenv("GATE_CROWDSEC_CREDENTIALS", "/crowdsec/local_api_credentials.yaml"),
		AuthMode:                authMode,
		OIDCIssuer:              getenv("GATE_OIDC_ISSUER", ""),
		OIDCClientID:            getenv("GATE_OIDC_CLIENT_ID", ""),
		OIDCClientSecret:        getenv("GATE_OIDC_CLIENT_SECRET", ""),
		OIDCRedirectURL:         getenv("GATE_OIDC_REDIRECT_URL", ""),
		AuthentikForwardURL:     getenv("AUTHENTIK_FORWARD_URL", "http://authentik-server:9000/outpost.goauthentik.io/auth/traefik"),
		WAFSidecars:             getenv("GATE_WAF_SIDECARS", "crs=http://waf-crs:8080,light=http://waf-light:8080,audit=http://waf-audit:8080"),
		CrowdsecContainer:       getenv("GATE_CROWDSEC_CONTAINER", "gate-crowdsec"),
		AutoUpdateProtections:   getenv("GATE_AUTO_UPDATE_PROTECTIONS", "false") == "true",
		AutoUpdateHours:         hours,
		PublicBaseURL:           strings.TrimRight(getenv("GATE_PUBLIC_URL", ""), "/"),
		LogDir:                  getenv("GATE_LOG_DIR", "/var/log/traefik"),
		ErrorPagesDir:           getenv("GATE_ERRORPAGES_DIR", "/errorpages"),
		GeoIPDBPath:             getenv("GATE_GEOIP_DB", ""),
		ACMEStoragePath:         getenv("GATE_ACME_STORAGE", "/letsencrypt/acme.json"),
		TrustedProxies:          parseCIDRList(os.Getenv("GATE_TRUSTED_PROXIES")),
		RealIPHeader:            http.CanonicalHeaderKey(strings.TrimSpace(os.Getenv("GATE_REAL_IP_HEADER"))),
	}
}

// parseCIDRList accepts CIDRs and bare IPs; invalid entries are dropped with a
// warning instead of failing the boot (a bad entry must never widen trust).
func parseCIDRList(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == ';' || r == '\n' || r == '\t' || r == '\r'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !strings.Contains(p, "/") {
			if ip := net.ParseIP(p); ip != nil {
				if ip.To4() != nil {
					p += "/32"
				} else {
					p += "/128"
				}
			} else {
				fmt.Fprintf(os.Stderr, "GATE_TRUSTED_PROXIES: ignoring invalid entry %q\n", p)
				continue
			}
		}
		if _, _, err := net.ParseCIDR(p); err != nil {
			fmt.Fprintf(os.Stderr, "GATE_TRUSTED_PROXIES: ignoring invalid entry %q\n", p)
			continue
		}
		out = append(out, p)
	}
	return out
}

// TrustedProxyNets parses TrustedProxies once for request-time checks.
// It accepts bare IPs as well as CIDRs so a Config built programmatically
// behaves the same as one parsed from the environment; invalid entries are
// dropped rather than widening trust.
func (c Config) TrustedProxyNets() []*net.IPNet {
	nets := make([]*net.IPNet, 0, len(c.TrustedProxies))
	for _, entry := range c.TrustedProxies {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if !strings.Contains(entry, "/") {
			ip := net.ParseIP(entry)
			if ip == nil {
				continue
			}
			bits := 128
			if ip.To4() != nil {
				bits = 32
			}
			nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		if _, n, err := net.ParseCIDR(entry); err == nil {
			nets = append(nets, n)
		}
	}
	return nets
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func mustEnv(k string) string {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" || strings.HasPrefix(v, "CHANGE_ME") {
		fmt.Fprintf(os.Stderr, "missing or placeholder env: %s\n", k)
		os.Exit(1)
	}
	return v
}

func parseAdminUsers(raw, defaultUser string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{defaultUser}
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == ';' || r == '\n'
	})
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" || seen[strings.ToLower(p)] {
			continue
		}
		seen[strings.ToLower(p)] = true
		out = append(out, p)
	}
	if len(out) == 0 {
		return []string{defaultUser}
	}
	return out
}

func (c Config) IsAdmin(username string) bool {
	for _, u := range c.AdminUsers {
		if strings.EqualFold(u, username) {
			return true
		}
	}
	return false
}

func (c Config) OIDCEnabled() bool {
	return (c.AuthMode == "oidc" || c.AuthMode == "both") &&
		c.OIDCIssuer != "" && c.OIDCClientID != "" && c.OIDCClientSecret != "" && c.OIDCRedirectURL != ""
}

func (c Config) LocalAuthEnabled() bool {
	return c.AuthMode == "local" || c.AuthMode == "both" || !c.OIDCEnabled()
}
