// Copyright (c) 2026 Carlo Savino — Over The Cloud — https://overthecloud.it
// SPDX-License-Identifier: MIT

package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const antibotCookie = "gate_ab"
const antibotTTL = 24 * time.Hour

// antibotCheck is Traefik forwardAuth for JS challenge (legacy endpoint).
func (s *Server) antibotCheck(c *gin.Context) {
	apps, _, _ := s.cache.Snapshot()
	host := forwardedHost(c)
	ip := clientIPFromRequest(c)
	app := findAppForHost(apps, host)
	if blocked, html := checkAntibot(c, app, ip, s.cfg.SessionSecret); blocked {
		c.Header("Content-Type", "text/html; charset=utf-8")
		c.Header("Cache-Control", "no-store")
		c.String(http.StatusForbidden, html)
		return
	}
	c.Status(http.StatusOK)
}

func issueAntibotToken(ip, secret string) string {
	exp := time.Now().Add(antibotTTL).Unix()
	payload := fmt.Sprintf("%s|%d", ip, exp)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))
	raw := payload + "|" + sig
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func verifyAntibotToken(token, ip, secret string) bool {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return false
	}
	parts := strings.Split(string(b), "|")
	if len(parts) != 3 {
		return false
	}
	if parts[0] != ip {
		return false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	payload := parts[0] + "|" + parts[1]
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(payload))
	want := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(parts[2]))
}