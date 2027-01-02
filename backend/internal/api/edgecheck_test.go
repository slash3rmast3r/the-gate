// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package api

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/overthecloud/the-gate/internal/models"
)

func TestCheckDenyCIDRs(t *testing.T) {
	groupID := uuid.New()
	group := models.IPGroup{ID: groupID, Kind: "deny", CIDRs: "10.0.0.0/8, 203.0.113.9"}
	groups := map[string]models.IPGroup{groupID.String(): group}
	app := &models.Application{DenyGroupID: groupID.String(), Enabled: true}

	cases := []struct {
		ip      string
		blocked bool
	}{
		{"10.1.2.3", true},    // inside CIDR
		{"203.0.113.9", true}, // bare IP entry
		{"203.0.113.10", false},
		{"198.51.100.1", false},
		{"not-an-ip", false},
	}
	for _, tc := range cases {
		if blocked, _ := checkDenyCIDRs(tc.ip, app, groups); blocked != tc.blocked {
			t.Errorf("checkDenyCIDRs(%q) = %v, want %v", tc.ip, blocked, tc.blocked)
		}
	}

	// A group of the wrong kind must never deny.
	allow := map[string]models.IPGroup{groupID.String(): {ID: groupID, Kind: "allow", CIDRs: "10.0.0.0/8"}}
	if blocked, _ := checkDenyCIDRs("10.1.2.3", app, allow); blocked {
		t.Error("allow-kind group must not deny")
	}
	// No application matched: nothing to enforce.
	if blocked, _ := checkDenyCIDRs("10.1.2.3", nil, groups); blocked {
		t.Error("nil app must not deny")
	}
}

func TestHostMatchesApp(t *testing.T) {
	a := models.Application{Host: "example.com", ExtraHosts: "alt.example.com, other.test"}
	for _, h := range []string{"example.com", "EXAMPLE.COM", "alt.example.com", "other.test"} {
		if !hostMatchesApp(a, h) {
			t.Errorf("expected %q to match", h)
		}
	}
	for _, h := range []string{"www.example.com", "evil.com", ""} {
		if hostMatchesApp(a, h) {
			t.Errorf("expected %q not to match", h)
		}
	}

	// www pairing only applies when a redirect mode is configured.
	w := models.Application{Host: "example.com", WWWRedirect: "force_apex"}
	if !hostMatchesApp(w, "www.example.com") {
		t.Error("force_apex should accept the www host")
	}
}

func TestFindAppForHostSkipsDisabled(t *testing.T) {
	apps := []models.Application{
		{ID: uuid.New(), Host: "off.example.com", Enabled: false},
		{ID: uuid.New(), Host: "on.example.com", Enabled: true},
	}
	if got := findAppForHost(apps, "off.example.com"); got != nil {
		t.Error("disabled application must not match")
	}
	if got := findAppForHost(apps, "on.example.com"); got == nil {
		t.Error("enabled application should match")
	}
}

func TestMatchOperator(t *testing.T) {
	cases := []struct {
		op, hay, want string
		expect        bool
	}{
		{"eq", "GET", "get", true},
		{"eq", "GET", "post", false},
		{"contains", "/admin/login", "ADMIN", true},
		{"contains", "/public", "admin", false},
		{"starts_with", "/admin/x", "/admin", true},
		{"starts_with", "/x/admin", "/admin", false},
		{"ends_with", "/file.php", ".PHP", true},
		{"ends_with", "/file.php", ".asp", false},
		{"in", "DELETE", "put,delete,patch", true},
		{"in", "GET", "put,delete", false},
		{"regex", "/wp-admin/x", "^/wp-(admin|login)", true},
		{"regex", "/safe", "^/wp-", false},
		{"regex", "anything", "([a-z", false}, // invalid pattern must not match
		{"nonsense", "a", "a", false},         // unknown operator must not match
	}
	for _, tc := range cases {
		if got := matchOperator(tc.op, tc.hay, tc.want); got != tc.expect {
			t.Errorf("matchOperator(%q, %q, %q) = %v, want %v", tc.op, tc.hay, tc.want, got, tc.expect)
		}
	}
}

func TestCompiledRegexCachesAndRejects(t *testing.T) {
	re1 := compiledRegex("^/a+")
	re2 := compiledRegex("^/a+")
	if re1 == nil || re1 != re2 {
		t.Fatal("expected the same cached instance")
	}
	if compiledRegex("([unclosed") != nil {
		t.Fatal("invalid pattern must return nil")
	}
	// Invalid patterns are cached as nil rather than recompiled every time.
	if compiledRegex("([unclosed") != nil {
		t.Fatal("invalid pattern must stay nil")
	}
}

func TestRuleMatchesHeaderField(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Api-Key", "secret-value")
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req

	r := models.SecurityRule{Field: "header", HeaderName: "X-Api-Key", Operator: "eq", Value: "secret-value"}
	if !ruleMatches(r, "h", "/u", "/u", "", "GET", "1.2.3.4", "ua", c) {
		t.Error("header rule should match")
	}

	// A header rule without a name must never match.
	r.HeaderName = ""
	if ruleMatches(r, "h", "/u", "/u", "", "GET", "1.2.3.4", "ua", c) {
		t.Error("header rule without header_name must not match")
	}

	// Unknown field must not match.
	r = models.SecurityRule{Field: "bogus", Operator: "eq", Value: "x"}
	if ruleMatches(r, "h", "/u", "/u", "", "GET", "1.2.3.4", "ua", c) {
		t.Error("unknown field must not match")
	}
}

func TestParseCountryCodes(t *testing.T) {
	got := parseCountryCodes("it, RU ; cn\nIT, xxx, z")
	want := []string{"IT", "RU", "CN"}
	if len(got) != len(want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	}
}

func TestSplitURI(t *testing.T) {
	p, q := splitURI("/a/b?x=1&y=2")
	if p != "/a/b" || q != "x=1&y=2" {
		t.Fatalf("got %q %q", p, q)
	}
	p, q = splitURI("/a/b")
	if p != "/a/b" || q != "" {
		t.Fatalf("got %q %q", p, q)
	}
}
