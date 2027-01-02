// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package traefiksync

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/overthecloud/the-gate/internal/models"
	"gopkg.in/yaml.v3"
)

func indexOf(list []string, want string) int {
	for i, v := range list {
		if v == want {
			return i
		}
	}
	return -1
}

func mustBefore(t *testing.T, mws []string, first, second string) {
	t.Helper()
	i, j := indexOf(mws, first), indexOf(mws, second)
	if i < 0 {
		t.Fatalf("%s missing from chain %v", first, mws)
	}
	if j < 0 {
		t.Fatalf("%s missing from chain %v", second, mws)
	}
	if i > j {
		t.Fatalf("%s must come before %s, got %v", first, second, mws)
	}
}

func defaultApp() models.Application {
	return models.Application{
		Enabled: true, WAFMode: "full", RateLimit: "soft", DefenseMode: "normal",
		HTTPFlood: true, BotProtect: true, Attacks: true, CustomErrors: true,
	}
}

// The errors middleware only rewrites responses produced after itself, and
// header middlewares only cover what they wrap. Both used to sit last, so
// blocked requests got neither branded error pages nor security headers.
func TestChainOrderCoversBlockedResponses(t *testing.T) {
	mws := middlewaresFor(defaultApp(), "allow", "basic", false)

	if mws[0] != "secure-headers@file" {
		t.Fatalf("secure-headers must be outermost, got %v", mws)
	}
	mustBefore(t, mws, "gate-errors@file", "gate-check@file")
	mustBefore(t, mws, "gate-errors@file", "waf-crs@file")
	mustBefore(t, mws, "gate-errors@file", "rate-limit-soft@file")
	mustBefore(t, mws, "gate-errors@file", "crowdsec@file")
}

// Cheap rejections first: a banned IP or a flood must not reach the control
// plane forwardAuth, bcrypt, or the WAF.
func TestChainOrderRejectsCheaplyFirst(t *testing.T) {
	a := defaultApp()
	a.AuthMode = "basic"
	a.BasicAuthUser, a.BasicAuthPass = "u", "p"
	mws := middlewaresFor(a, "allow", "basic", true)

	mustBefore(t, mws, "crowdsec@file", "rate-limit-soft@file")
	mustBefore(t, mws, "rate-limit-soft@file", "allow@file")
	mustBefore(t, mws, "allow@file", "basic@file")
	mustBefore(t, mws, "basic@file", "gate-check@file")
	mustBefore(t, mws, "gate-check@file", "waf-crs@file")
}

func TestChainOmitsDisabledFeatures(t *testing.T) {
	a := defaultApp()
	a.CustomErrors = false
	a.HTTPFlood = false
	a.Attacks = false
	a.BotProtect = false
	a.WAFMode = "off"
	mws := middlewaresFor(a, "allow", "basic", false)

	for _, unwanted := range []string{
		"gate-errors@file", "rate-limit-soft@file", "crowdsec@file",
		"waf-crs@file", "allow@file", "basic@file",
	} {
		if indexOf(mws, unwanted) >= 0 {
			t.Errorf("%s should not be present: %v", unwanted, mws)
		}
	}
	// gate-check is unconditional: the handler no-ops disabled features.
	if indexOf(mws, "gate-check@file") < 0 {
		t.Errorf("gate-check must always be present: %v", mws)
	}
	if indexOf(mws, "secure-headers@file") < 0 {
		t.Errorf("secure-headers must always be present: %v", mws)
	}
}

func TestUnderAttackModeForcesHardening(t *testing.T) {
	a := defaultApp()
	a.DefenseMode = "under_attack"
	a.RateLimit = "soft"
	mws := middlewaresFor(a, "allow", "basic", false)

	for _, want := range []string{"crowdsec@file", "rate-limit-dos@file", "waf-crs@file"} {
		if indexOf(mws, want) < 0 {
			t.Errorf("under_attack must include %s: %v", want, mws)
		}
	}
	if indexOf(mws, "rate-limit-soft@file") >= 0 {
		t.Errorf("under_attack must not keep the soft limiter: %v", mws)
	}
}

func TestAuditModeUsesDetectionOnlyWAF(t *testing.T) {
	a := defaultApp()
	a.DefenseMode = "audit"
	mws := middlewaresFor(a, "allow", "basic", false)
	if indexOf(mws, "waf-audit@file") < 0 {
		t.Errorf("audit mode should use waf-audit: %v", mws)
	}
	if indexOf(mws, "waf-crs@file") >= 0 {
		t.Errorf("audit mode must not block with waf-crs: %v", mws)
	}
}

func TestNoDuplicateMiddlewares(t *testing.T) {
	a := defaultApp()
	a.DefenseMode = "under_attack"
	a.WAFMode = "crowdsec-only"
	mws := middlewaresFor(a, "allow", "basic", true)

	seen := map[string]bool{}
	for _, m := range mws {
		if seen[m] {
			t.Fatalf("duplicate middleware %q in %v", m, mws)
		}
		seen[m] = true
	}
}

// trustForwardHeader on gate-check would let clients spoof their source IP and
// bypass every edge check, so assert it on the parsed document rather than by
// string matching (the surrounding comment mentions the key on purpose).
func TestFallbackMiddlewaresDoNotTrustForwardedHeaders(t *testing.T) {
	var doc struct {
		HTTP struct {
			Middlewares map[string]struct {
				ForwardAuth struct {
					Address            string `yaml:"address"`
					TrustForwardHeader bool   `yaml:"trustForwardHeader"`
				} `yaml:"forwardAuth"`
			} `yaml:"middlewares"`
		} `yaml:"http"`
	}
	if err := yaml.Unmarshal([]byte(minimalMiddlewares), &doc); err != nil {
		t.Fatalf("fallback middlewares are not valid YAML: %v", err)
	}

	gc, ok := doc.HTTP.Middlewares["gate-check"]
	if !ok {
		t.Fatal("gate-check middleware missing from fallback")
	}
	if gc.ForwardAuth.TrustForwardHeader {
		t.Error("gate-check must not set trustForwardHeader")
	}
	if gc.ForwardAuth.Address == "" {
		t.Error("gate-check forwardAuth address missing")
	}

	// The superseded per-feature endpoints must be gone.
	for _, removed := range []string{"gate-geocheck", "gate-antibot", "gate-dnsbl", "gate-rules"} {
		if _, found := doc.HTTP.Middlewares[removed]; found {
			t.Errorf("legacy middleware %q should have been removed", removed)
		}
	}
}

// The shipped template is what operators actually run; the Go fallback is only
// used when it is missing, so assert the same property on the real file.
func TestShippedTemplateDoesNotTrustForwardedHeaders(t *testing.T) {
	path := filepath.Join("..", "..", "..", "traefik", "dynamic", "middlewares.yml.template")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("template not reachable from here: %v", err)
	}
	// The template carries ${...} placeholders, which are still valid YAML.
	var doc struct {
		HTTP struct {
			Middlewares map[string]struct {
				ForwardAuth struct {
					TrustForwardHeader bool `yaml:"trustForwardHeader"`
				} `yaml:"forwardAuth"`
			} `yaml:"middlewares"`
		} `yaml:"http"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("shipped template is not valid YAML: %v", err)
	}
	gc, ok := doc.HTTP.Middlewares["gate-check"]
	if !ok {
		t.Fatal("gate-check missing from shipped template")
	}
	if gc.ForwardAuth.TrustForwardHeader {
		t.Error("shipped gate-check must not set trustForwardHeader")
	}
}
