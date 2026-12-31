package protections

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeSidecar stands in for owasp/modsecurity-crs. blocks decides whether it
// rejects a request carrying the attack probe, which is the single behaviour
// the self-test is there to detect.
func fakeSidecar(t *testing.T, blocks bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if blocks && strings.Contains(strings.ToUpper(r.URL.RawQuery), "UNION") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func resultByName(t *testing.T, results []SidecarResult, name string) SidecarResult {
	t.Helper()
	for _, r := range results {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no result for profile %q in %+v", name, results)
	return SidecarResult{}
}

func TestParseSidecarsRejectsMalformedEntries(t *testing.T) {
	for _, spec := range []string{
		"http://waf-crs:8080",           // no name: blocking expectation unknown
		"crs=",                          // no url
		"=http://waf-crs:8080",          // no name
		"crs=waf-crs:8080",              // no scheme
		"",                              // nothing configured
	} {
		if _, err := ParseSidecars(spec); err == nil {
			t.Errorf("ParseSidecars(%q) accepted a malformed spec", spec)
		}
	}
}

func TestParseSidecarsMarksAuditAsDetectionOnly(t *testing.T) {
	got, err := ParseSidecars("crs=http://waf-crs:8080, audit=http://waf-audit:8080/")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d sidecars, want 2", len(got))
	}
	if got[0].DetectionOnly {
		t.Error("the crs profile must be expected to block")
	}
	if !got[1].DetectionOnly {
		t.Error("the audit profile must be expected to pass traffic through")
	}
	if got[1].URL != "http://waf-audit:8080" {
		t.Errorf("trailing slash not trimmed: %q", got[1].URL)
	}
}

// The point of the whole self-test: a sidecar that answers happily but no
// longer blocks must be reported as failing.
func TestCheckWAFFailsWhenAProfileStopsBlocking(t *testing.T) {
	good := fakeSidecar(t, true)
	broken := fakeSidecar(t, false)

	results, err := CheckWAF(context.Background(), "crs="+good.URL+",light="+broken.URL)
	if err != nil {
		t.Fatal(err)
	}

	crs := resultByName(t, results, "crs")
	if !crs.OK || !crs.BlocksAttack {
		t.Errorf("working profile reported as failing: %+v", crs)
	}

	light := resultByName(t, results, "light")
	if light.OK {
		t.Error("a profile that let SQL injection through was reported as OK")
	}
	if !light.Reachable || !light.AllowsClean {
		t.Errorf("the broken profile was reachable and allowed clean traffic: %+v", light)
	}
	if !strings.Contains(light.Detail, "NOT blocked") {
		t.Errorf("detail does not say what went wrong: %q", light.Detail)
	}
}

func TestCheckWAFAcceptsDetectionOnlyPassThrough(t *testing.T) {
	results, err := CheckWAF(context.Background(), "audit="+fakeSidecar(t, false).URL)
	if err != nil {
		t.Fatal(err)
	}
	audit := resultByName(t, results, "audit")
	if !audit.OK {
		t.Errorf("detection-only profile must pass traffic through: %+v", audit)
	}
}

// The inverse mistake: an audit sidecar configured as enforcing would silently
// start returning 403 to traffic an operator expected to be observed only.
func TestCheckWAFFlagsDetectionOnlyProfileThatBlocks(t *testing.T) {
	results, err := CheckWAF(context.Background(), "audit="+fakeSidecar(t, true).URL)
	if err != nil {
		t.Fatal(err)
	}
	audit := resultByName(t, results, "audit")
	if audit.OK {
		t.Error("an enforcing audit profile was reported as healthy")
	}
	if !strings.Contains(audit.Detail, "enforcing") {
		t.Errorf("detail does not explain the mismatch: %q", audit.Detail)
	}
}

func TestCheckWAFReportsUnreachableSidecarWithoutFailing(t *testing.T) {
	down := fakeSidecar(t, true)
	down.Close() // nothing is listening any more

	results, err := CheckWAF(context.Background(), "crs="+down.URL)
	if err != nil {
		t.Fatalf("a dead sidecar must be a result, not a transport error: %v", err)
	}
	crs := resultByName(t, results, "crs")
	if crs.Reachable || crs.OK {
		t.Errorf("dead sidecar reported as reachable: %+v", crs)
	}
	if !strings.Contains(crs.Detail, "unreachable") {
		t.Errorf("detail does not mention reachability: %q", crs.Detail)
	}
}

func TestSummariseWAFNamesTheFailingProfiles(t *testing.T) {
	ok := SummariseWAF([]SidecarResult{{Name: "crs", OK: true}, {Name: "audit", OK: true}})
	if !strings.Contains(ok, "passed") {
		t.Errorf("healthy summary reads wrong: %q", ok)
	}
	bad := SummariseWAF([]SidecarResult{{Name: "crs", OK: true}, {Name: "light", OK: false}})
	if !strings.Contains(bad, "FAILED") || !strings.Contains(bad, "light") {
		t.Errorf("summary must name the failing profile, got %q", bad)
	}
}
