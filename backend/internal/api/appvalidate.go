// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package api

import (
	"net/url"
	"strings"

	"github.com/overthecloud/the-gate/internal/models"
)

// validateApplication normalises and checks an application payload.
//
// It is shared by create, update and import: previously only the create
// handler checked the upstream scheme, so an import or an update could store
// an upstream Traefik cannot route (or a non-http scheme entirely), and enum
// fields were only validated on the bulk endpoint.
func validateApplication(a *models.Application) error {
	a.Name = strings.TrimSpace(a.Name)
	a.Host = strings.ToLower(strings.TrimSpace(a.Host))
	a.UpstreamURL = strings.TrimSpace(a.UpstreamURL)

	if a.Name == "" || a.Host == "" || a.UpstreamURL == "" {
		return errMsg("name, host, upstream_url required")
	}
	if strings.ContainsAny(a.Host, " \t`'\"") {
		return errMsg("host contains invalid characters")
	}
	if err := validateUpstream(a.UpstreamURL); err != nil {
		return err
	}

	if a.AuthMode == "" {
		a.AuthMode = "none"
	}
	a.AuthMode = strings.ToLower(a.AuthMode)
	switch a.AuthMode {
	case "none", "basic":
	case "authentik", "forward-auth", "sso":
		a.AuthMode = "authentik"
	default:
		return errMsg("auth_mode must be none, basic, or authentik")
	}
	if a.AuthMode == "basic" && (a.BasicAuthUser == "" || a.BasicAuthPass == "") {
		return errMsg("basic auth requires user and password")
	}

	if err := oneOf("waf_mode", &a.WAFMode, "full", "full", "light", "crowdsec-only", "off"); err != nil {
		return err
	}
	if err := oneOf("rate_limit", &a.RateLimit, "soft", "soft", "strict", "dos", "off"); err != nil {
		return err
	}
	if err := oneOf("defense_mode", &a.DefenseMode, "normal", "normal", "audit", "under_attack"); err != nil {
		return err
	}
	if err := oneOf("antibot_mode", &a.AntibotMode, "off", "off", "js"); err != nil {
		return err
	}
	if err := oneOf("www_redirect", &a.WWWRedirect, "off", "off", "force_www", "force_apex"); err != nil {
		return err
	}

	if strings.TrimSpace(a.PathPrefix) == "" {
		a.PathPrefix = "/"
	}
	if !strings.HasPrefix(a.PathPrefix, "/") {
		return errMsg("path_prefix must start with /")
	}
	a.BlockedCountries = strings.ToUpper(strings.TrimSpace(a.BlockedCountries))
	return nil
}

// validateUpstream rejects anything Traefik cannot use as a backend URL.
func validateUpstream(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errMsg("upstream_url is not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errMsg("upstream_url must start with http:// or https://")
	}
	if u.Host == "" {
		return errMsg("upstream_url must include a host")
	}
	return nil
}

// oneOf normalises *field to lowercase, applies def when empty and checks the
// result against allowed.
func oneOf(name string, field *string, def string, allowed ...string) error {
	v := strings.ToLower(strings.TrimSpace(*field))
	if v == "" {
		v = def
	}
	for _, a := range allowed {
		if v == a {
			*field = v
			return nil
		}
	}
	return errMsg("invalid " + name + ": " + v)
}
