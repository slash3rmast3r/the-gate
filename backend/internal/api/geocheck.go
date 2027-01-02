// Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
// SPDX-License-Identifier: LicenseRef-TheGate-EULA

package api

import "strings"

func parseCountryCodes(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == '\r' || r == '\t' || r == ';'
	})
	out := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, p := range parts {
		p = strings.ToUpper(strings.TrimSpace(p))
		if len(p) != 2 || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}
