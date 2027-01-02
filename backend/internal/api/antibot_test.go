// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package api

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestAntibotTokenRoundTrip(t *testing.T) {
	const secret = "test-secret"
	tok := issueAntibotToken("203.0.113.9", secret)
	if !verifyAntibotToken(tok, "203.0.113.9", secret) {
		t.Fatal("freshly issued token should verify")
	}
}

func TestAntibotTokenRejectsTampering(t *testing.T) {
	const secret = "test-secret"
	tok := issueAntibotToken("203.0.113.9", secret)

	if verifyAntibotToken(tok, "198.51.100.1", secret) {
		t.Error("token must be bound to the issuing IP")
	}
	if verifyAntibotToken(tok, "203.0.113.9", "other-secret") {
		t.Error("token must not verify under a different secret")
	}
	if verifyAntibotToken("not-base64!!", "203.0.113.9", secret) {
		t.Error("malformed token must be rejected")
	}
	if verifyAntibotToken("", "203.0.113.9", secret) {
		t.Error("empty token must be rejected")
	}

	// Forged payload with a bogus signature.
	forged := base64.RawURLEncoding.EncodeToString([]byte("203.0.113.9|99999999999|deadbeef"))
	if verifyAntibotToken(forged, "203.0.113.9", secret) {
		t.Error("forged signature must be rejected")
	}

	// Expired token: valid signature, past expiry.
	raw, err := base64.RawURLEncoding.DecodeString(tok)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 3 {
		t.Fatalf("unexpected token layout: %q", raw)
	}
	expired := base64.RawURLEncoding.EncodeToString([]byte(parts[0] + "|1|" + parts[2]))
	if verifyAntibotToken(expired, "203.0.113.9", secret) {
		t.Error("expired token must be rejected")
	}
}
