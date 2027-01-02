// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package api

import (
	"testing"

	"github.com/overthecloud/the-gate/internal/models"
)

func validApp() models.Application {
	return models.Application{
		Name:        "demo",
		Host:        "Demo.Example.COM",
		UpstreamURL: "http://waf-sink:80",
	}
}

func TestValidateApplicationNormalises(t *testing.T) {
	a := validApp()
	if err := validateApplication(&a); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if a.Host != "demo.example.com" {
		t.Errorf("host not lowercased: %q", a.Host)
	}
	if a.AuthMode != "none" || a.WAFMode != "full" || a.RateLimit != "soft" ||
		a.DefenseMode != "normal" || a.AntibotMode != "off" || a.WWWRedirect != "off" {
		t.Errorf("defaults not applied: %+v", a)
	}
	if a.PathPrefix != "/" {
		t.Errorf("path_prefix default: %q", a.PathPrefix)
	}
}

func TestValidateApplicationRejectsBadUpstream(t *testing.T) {
	for _, upstream := range []string{
		"",
		"waf-sink:80", // no scheme
		"file:///etc/passwd",
		"ftp://example.com",
		"http://",
		"://nope",
	} {
		a := validApp()
		a.UpstreamURL = upstream
		if err := validateApplication(&a); err == nil {
			t.Errorf("upstream %q should have been rejected", upstream)
		}
	}
}

func TestValidateApplicationRejectsBadEnums(t *testing.T) {
	cases := []func(*models.Application){
		func(a *models.Application) { a.WAFMode = "turbo" },
		func(a *models.Application) { a.RateLimit = "insane" },
		func(a *models.Application) { a.DefenseMode = "panic" },
		func(a *models.Application) { a.AntibotMode = "captcha" },
		func(a *models.Application) { a.WWWRedirect = "maybe" },
		func(a *models.Application) { a.AuthMode = "ldap" },
		func(a *models.Application) { a.PathPrefix = "no-slash" },
		func(a *models.Application) { a.Host = "bad host" },
		func(a *models.Application) { a.Name = "" },
	}
	for i, mutate := range cases {
		a := validApp()
		mutate(&a)
		if err := validateApplication(&a); err == nil {
			t.Errorf("case %d should have been rejected", i)
		}
	}
}

func TestValidateApplicationBasicAuthNeedsCredentials(t *testing.T) {
	a := validApp()
	a.AuthMode = "basic"
	if err := validateApplication(&a); err == nil {
		t.Error("basic auth without credentials must be rejected")
	}
	a.BasicAuthUser, a.BasicAuthPass = "u", "p"
	if err := validateApplication(&a); err != nil {
		t.Errorf("basic auth with credentials should pass: %v", err)
	}
}

func TestValidateApplicationAliasesAuthMode(t *testing.T) {
	for _, alias := range []string{"authentik", "forward-auth", "sso"} {
		a := validApp()
		a.AuthMode = alias
		if err := validateApplication(&a); err != nil {
			t.Fatalf("alias %q rejected: %v", alias, err)
		}
		if a.AuthMode != "authentik" {
			t.Errorf("alias %q not normalised, got %q", alias, a.AuthMode)
		}
	}
}

func TestValidateSecurityRule(t *testing.T) {
	ok := models.SecurityRule{
		Name: "block wp", Scope: "global", Field: "path",
		Operator: "starts_with", Value: "/wp-", Action: "block",
	}
	if err := validateSecurityRule(&ok); err != nil {
		t.Fatalf("valid rule rejected: %v", err)
	}
	if ok.Priority != 100 {
		t.Errorf("default priority: %d", ok.Priority)
	}

	bad := []models.SecurityRule{
		{Name: "", Scope: "global", Field: "path", Operator: "eq", Value: "x", Action: "block"},
		{Name: "n", Scope: "nope", Field: "path", Operator: "eq", Value: "x", Action: "block"},
		{Name: "n", Scope: "app", Field: "path", Operator: "eq", Value: "x", Action: "block"}, // app scope needs app_id
		{Name: "n", Scope: "global", Field: "bogus", Operator: "eq", Value: "x", Action: "block"},
		{Name: "n", Scope: "global", Field: "header", Operator: "eq", Value: "x", Action: "block"}, // needs header_name
		{Name: "n", Scope: "global", Field: "path", Operator: "bogus", Value: "x", Action: "block"},
		{Name: "n", Scope: "global", Field: "path", Operator: "eq", Value: "", Action: "block"},
		{Name: "n", Scope: "global", Field: "path", Operator: "regex", Value: "([bad", Action: "block"},
		{Name: "n", Scope: "global", Field: "path", Operator: "eq", Value: "x", Action: "destroy"},
	}
	for i := range bad {
		r := bad[i]
		if err := validateSecurityRule(&r); err == nil {
			t.Errorf("rule %d should have been rejected: %+v", i, r)
		}
	}
}

func TestValidateSecurityRuleClearsAppIDOnGlobal(t *testing.T) {
	r := models.SecurityRule{
		Name: "n", Scope: "global", AppID: "leftover", Field: "ip",
		Operator: "eq", Value: "1.2.3.4", Action: "allow",
	}
	if err := validateSecurityRule(&r); err != nil {
		t.Fatal(err)
	}
	if r.AppID != "" {
		t.Errorf("global rule kept app_id: %q", r.AppID)
	}
}
