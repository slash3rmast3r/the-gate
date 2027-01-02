// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package api

import (
	"net"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/overthecloud/the-gate/internal/config"
)

func newTestServer(trusted []string, realIPHeader string) *Server {
	cfg := config.Config{TrustedProxies: trusted, RealIPHeader: realIPHeader}
	return &Server{cfg: cfg, trustedNets: cfg.TrustedProxyNets()}
}

func requestWith(remoteAddr string, headers map[string]string) *gin.Context {
	req := httptest.NewRequest("GET", "/internal/check", nil)
	req.RemoteAddr = remoteAddr
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req
	return c
}

// A client must not be able to choose the IP the edge checks run against:
// this is what previously allowed bypassing deny groups, geo-block and DNSBL.
func TestClientIPIgnoresSpoofedHeaders(t *testing.T) {
	s := newTestServer(nil, "")

	cases := []struct {
		name    string
		headers map[string]string
		want    string
	}{
		{
			name:    "x-real-ip is not trusted",
			headers: map[string]string{"X-Real-Ip": "1.2.3.4", "X-Forwarded-For": "203.0.113.9"},
			want:    "203.0.113.9",
		},
		{
			name:    "cf-connecting-ip is not trusted without configuration",
			headers: map[string]string{"Cf-Connecting-Ip": "1.2.3.4", "X-Forwarded-For": "203.0.113.9"},
			want:    "203.0.113.9",
		},
		{
			name:    "prepended xff entries are ignored",
			headers: map[string]string{"X-Forwarded-For": "1.2.3.4, 5.6.7.8, 203.0.113.9"},
			want:    "203.0.113.9",
		},
		{
			name:    "garbage xff falls back to the peer",
			headers: map[string]string{"X-Forwarded-For": "not-an-ip"},
			want:    "172.23.223.10",
		},
		{
			name:    "no headers uses the peer",
			headers: nil,
			want:    "172.23.223.10",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := s.clientIPFromRequest(requestWith("172.23.223.10:4567", tc.headers))
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// Opt-in: behind Cloudflare the operator declares the proxy range, and only
// then is the vendor header honoured.
func TestClientIPHonoursRealIPHeaderFromTrustedProxy(t *testing.T) {
	s := newTestServer([]string{"172.23.223.0/24"}, "Cf-Connecting-Ip")

	got := s.clientIPFromRequest(requestWith("172.23.223.10:4567", map[string]string{
		"Cf-Connecting-Ip": "198.51.100.7",
		"X-Forwarded-For":  "203.0.113.9",
	}))
	if got != "198.51.100.7" {
		t.Fatalf("trusted proxy: got %q", got)
	}

	// Same header, untrusted peer: must be ignored.
	s2 := newTestServer([]string{"10.0.0.0/8"}, "Cf-Connecting-Ip")
	got = s2.clientIPFromRequest(requestWith("172.23.223.10:4567", map[string]string{
		"Cf-Connecting-Ip": "198.51.100.7",
		"X-Forwarded-For":  "203.0.113.9",
	}))
	if got != "203.0.113.9" {
		t.Fatalf("untrusted peer: got %q", got)
	}
}

func TestNormalizeIP(t *testing.T) {
	cases := map[string]string{
		" 203.0.113.9 ":    "203.0.113.9",
		"203.0.113.9:1234": "203.0.113.9",
		"[2001:db8::1]":    "2001:db8::1",
		"2001:db8::1":      "2001:db8::1",
		"not-an-ip":        "",
		"":                 "",
		"1.2.3.4.5":        "",
	}
	for in, want := range cases {
		if got := normalizeIP(in); got != want {
			t.Errorf("normalizeIP(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLastForwardedFor(t *testing.T) {
	if got := lastForwardedFor("1.2.3.4, 203.0.113.9"); got != "203.0.113.9" {
		t.Fatalf("got %q", got)
	}
	// A trailing garbage entry must not hide the real last valid address.
	if got := lastForwardedFor("203.0.113.9, junk"); got != "203.0.113.9" {
		t.Fatalf("got %q", got)
	}
	if got := lastForwardedFor(""); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestTrustedProxy(t *testing.T) {
	s := newTestServer([]string{"172.23.223.0/24", "10.1.2.3"}, "")
	if !s.trustedProxy("172.23.223.10") {
		t.Error("expected CIDR member to be trusted")
	}
	if !s.trustedProxy("10.1.2.3") {
		t.Error("expected bare IP entry to be trusted")
	}
	if s.trustedProxy("203.0.113.9") {
		t.Error("outsider must not be trusted")
	}
	if s.trustedProxy("garbage") {
		t.Error("invalid address must not be trusted")
	}
}

func TestTrustedProxyNetsSkipsInvalidEntries(t *testing.T) {
	cfg := config.Config{TrustedProxies: []string{"172.23.223.0/24"}}
	nets := cfg.TrustedProxyNets()
	if len(nets) != 1 {
		t.Fatalf("expected 1 net, got %d", len(nets))
	}
	if !nets[0].Contains(net.ParseIP("172.23.223.5")) {
		t.Error("net should contain address")
	}
}
