package protections

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// A WAF that silently stops inspecting looks exactly like a WAF that is
// working: traffic flows and nothing is logged. The old CRS downgrade went
// unnoticed for that reason — the audit trail said "installed" twice a day and
// read as routine success.
//
// So instead of reporting a version string and trusting it, this probes each
// sidecar with a request that the Core Rule Set must reject. A profile that
// fails to block is reported as failing, whatever its configuration claims.

// selfTestPath keeps the probes on an obvious URL, so they are recognisable in
// the sidecar audit log and are never confused with real traffic.
const selfTestPath = "/gate-waf-selftest"

// attackQuery is a textbook SQL injection: it crosses the default inbound
// anomaly threshold on its own, at every paranoia level CRS ships.
const attackQuery = "?id=1%20UNION%20SELECT%20password%20FROM%20users--"

// SidecarResult is one profile's verdict.
type SidecarResult struct {
	Name          string `json:"name"`
	URL           string `json:"url"`
	Reachable     bool   `json:"reachable"`
	AllowsClean   bool   `json:"allows_clean"`
	BlocksAttack  bool   `json:"blocks_attack"`
	DetectionOnly bool   `json:"detection_only"`
	OK            bool   `json:"ok"`
	Detail        string `json:"detail"`
}

// ParseSidecars reads the "name=url,name=url" form used by GATE_WAF_SIDECARS.
// Entries without a name are rejected rather than guessed at: the name decides
// whether blocking is expected, so getting it wrong would invert the verdict.
func ParseSidecars(spec string) ([]SidecarResult, error) {
	var out []SidecarResult
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, url, found := strings.Cut(part, "=")
		name, url = strings.TrimSpace(name), strings.TrimSpace(url)
		if !found || name == "" || url == "" {
			return nil, fmt.Errorf("malformed sidecar entry %q, want name=url", part)
		}
		if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
			return nil, fmt.Errorf("sidecar %q: url must be http(s), got %q", name, url)
		}
		out = append(out, SidecarResult{
			Name: name,
			URL:  strings.TrimRight(url, "/"),
			// The audit profile runs DetectionOnly, so for it a request that
			// passes through is the correct behaviour, not a failure.
			DetectionOnly: name == "audit",
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no WAF sidecars configured")
	}
	return out, nil
}

// CheckWAF probes every configured sidecar and reports what each one actually
// did. It never returns an error for a failing WAF: a sidecar that is down or
// no longer blocking is a result to show, not a transport failure.
func CheckWAF(ctx context.Context, spec string) ([]SidecarResult, error) {
	targets, err := ParseSidecars(spec)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 10 * time.Second}

	var wg sync.WaitGroup
	for i := range targets {
		wg.Add(1)
		go func(r *SidecarResult) {
			defer wg.Done()
			probe(ctx, client, r)
		}(&targets[i])
	}
	wg.Wait()

	sort.Slice(targets, func(i, j int) bool { return targets[i].Name < targets[j].Name })
	return targets, nil
}

func probe(ctx context.Context, client *http.Client, r *SidecarResult) {
	cleanCode, err := status(ctx, client, r.URL+selfTestPath)
	if err != nil {
		r.Detail = "sidecar unreachable: " + err.Error()
		return
	}
	r.Reachable = true
	// The sidecar proxies cleared requests to the sink, which answers 200 to
	// anything. Anything below 400 means the request was not rejected.
	r.AllowsClean = cleanCode < 400

	attackCode, err := status(ctx, client, r.URL+selfTestPath+attackQuery)
	if err != nil {
		r.Detail = "sidecar stopped responding during the attack probe: " + err.Error()
		return
	}
	r.BlocksAttack = attackCode == http.StatusForbidden

	switch {
	case !r.AllowsClean:
		r.Detail = fmt.Sprintf("a harmless request was rejected with HTTP %d; the rule set is too strict or the sink is down", cleanCode)
	case r.DetectionOnly && r.BlocksAttack:
		r.Detail = "detection-only profile blocked a request; it is enforcing when it should only log"
	case r.DetectionOnly:
		r.OK = true
		r.Detail = fmt.Sprintf("detection only: attack passed through with HTTP %d, as configured", attackCode)
	case !r.BlocksAttack:
		r.Detail = fmt.Sprintf("SQL injection was NOT blocked (HTTP %d) — this profile is not protecting anything", attackCode)
	default:
		r.OK = true
		r.Detail = "clean request allowed, SQL injection blocked with 403"
	}
}

func status(ctx context.Context, client *http.Client, url string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}

// SummariseWAF renders one line for the audit trail. It names the failing
// profiles rather than reporting a count, so the entry is actionable on its
// own, without going back to the API.
func SummariseWAF(results []SidecarResult) string {
	var bad []string
	for _, r := range results {
		if !r.OK {
			bad = append(bad, r.Name)
		}
	}
	if len(bad) == 0 {
		return fmt.Sprintf("WAF self-test passed on all %d profiles", len(results))
	}
	return fmt.Sprintf("WAF self-test FAILED on %d of %d profiles: %s",
		len(bad), len(results), strings.Join(bad, ", "))
}
