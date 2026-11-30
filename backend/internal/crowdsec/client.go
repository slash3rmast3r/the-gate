package crowdsec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

type Client struct {
	base     string
	bouncer  string // X-Api-Key — read-only decisions
	machine  string
	password string
	hc       *http.Client

	mu    sync.Mutex
	token string
	exp   time.Time
}

type machineCredsFile struct {
	URL      string `yaml:"url"`
	Login    string `yaml:"login"`
	Password string `yaml:"password"`
}

func New(base, bouncerKey string) *Client {
	return &Client{
		base:    stringsTrimSlash(base),
		bouncer: bouncerKey,
		hc:      &http.Client{Timeout: 12 * time.Second},
	}
}

// WithMachine enables JWT watcher auth for write operations (add/delete decisions).
func (c *Client) WithMachine(login, password string) *Client {
	c.machine = strings.TrimSpace(login)
	c.password = strings.TrimSpace(password)
	return c
}

// LoadMachineCredentials reads CrowdSec local_api_credentials.yaml (login/password).
func LoadMachineCredentials(path string) (login, password string, err error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", "", fmt.Errorf("credentials path empty")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	var f machineCredsFile
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return "", "", err
	}
	if strings.TrimSpace(f.Login) == "" || strings.TrimSpace(f.Password) == "" {
		return "", "", fmt.Errorf("credentials file missing login/password")
	}
	return strings.TrimSpace(f.Login), strings.TrimSpace(f.Password), nil
}

func stringsTrimSlash(s string) string {
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

type Decision struct {
	ID        int    `json:"id"`
	Origin    string `json:"origin"`
	Type      string `json:"type"`
	Scope     string `json:"scope"`
	Value     string `json:"value"`
	Duration  string `json:"duration"`
	Scenario  string `json:"scenario"`
	Simulated bool   `json:"simulated"`
}

func (c *Client) Decisions(limit int) ([]Decision, error) {
	if c.bouncer == "" {
		return nil, fmt.Errorf("crowdsec bouncer key empty")
	}
	endpoint := c.base + "/v1/decisions"
	if limit > 0 {
		endpoint += "?limit=" + strconv.Itoa(limit)
	}
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Api-Key", c.bouncer)
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("crowdsec %d: %s", resp.StatusCode, string(body))
	}
	if len(body) == 0 || string(body) == "null" {
		return []Decision{}, nil
	}
	var out []Decision
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) AddDecision(scope, value, typ, duration, reason string) error {
	if scope == "" {
		scope = "Ip"
	}
	if typ == "" {
		typ = "ban"
	}
	if duration == "" {
		duration = "87600h"
	}
	if reason == "" {
		reason = "the-gate"
	}
	body, _ := json.Marshal([]map[string]any{{
		"scope":    scope,
		"value":    value,
		"type":     typ,
		"duration": duration,
		"scenario": reason,
		"origin":   "the-gate",
	}})
	req, err := http.NewRequest(http.MethodPost, c.base+"/v1/decisions", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.doWatcher(req)
}

func (c *Client) DeleteDecision(scope, value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return fmt.Errorf("value required")
	}
	attempts := []url.Values{
		{"ip": {value}},
		{"value": {value}},
	}
	if scope != "" {
		attempts = append([]url.Values{{"scope": {scope}, "value": {value}}}, attempts...)
	}
	var last error
	for _, q := range attempts {
		req, err := http.NewRequest(http.MethodDelete, c.base+"/v1/decisions?"+q.Encode(), nil)
		if err != nil {
			last = err
			continue
		}
		if err := c.doWatcher(req); err != nil {
			last = err
			continue
		}
		return nil
	}
	if last == nil {
		last = fmt.Errorf("delete decision failed")
	}
	return last
}

func (c *Client) DeleteDecisionByID(id int) error {
	if id <= 0 {
		return fmt.Errorf("id required")
	}
	req, err := http.NewRequest(http.MethodDelete, c.base+"/v1/decisions/"+strconv.Itoa(id), nil)
	if err != nil {
		return err
	}
	return c.doWatcher(req)
}

// DeleteAllDecisions removes every active decision visible via the bouncer API.
func (c *Client) DeleteAllDecisions() (removed int, err error) {
	// Prefer LAPI bulk delete when accepted by this CrowdSec version.
	req, err := http.NewRequest(http.MethodDelete, c.base+"/v1/decisions", nil)
	if err == nil {
		if err := c.doWatcher(req); err == nil {
			return -1, nil // unknown count — caller may refresh list
		}
	}
	list, err := c.Decisions(0)
	if err != nil {
		return 0, err
	}
	var first error
	for _, d := range list {
		if d.ID > 0 {
			if e := c.DeleteDecisionByID(d.ID); e != nil {
				if first == nil {
					first = e
				}
				continue
			}
			removed++
			continue
		}
		if e := c.DeleteDecision(d.Scope, d.Value); e != nil {
			if first == nil {
				first = e
			}
			continue
		}
		removed++
	}
	if removed == 0 && first != nil {
		return 0, first
	}
	return removed, nil
}

func (c *Client) doWatcher(req *http.Request) error {
	token, err := c.watcherToken()
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode == http.StatusUnauthorized {
		// token may have expired — refresh once
		c.mu.Lock()
		c.token, c.exp = "", time.Time{}
		c.mu.Unlock()
		token, err = c.watcherToken()
		if err != nil {
			return err
		}
		req2 := req.Clone(req.Context())
		if req.Body != nil && req.GetBody != nil {
			bodyR, err := req.GetBody()
			if err != nil {
				return err
			}
			req2.Body = bodyR
		}
		req2.Header.Set("Authorization", "Bearer "+token)
		resp2, err := c.hc.Do(req2)
		if err != nil {
			return err
		}
		defer resp2.Body.Close()
		body2, _ := io.ReadAll(resp2.Body)
		if resp2.StatusCode >= 300 {
			return fmt.Errorf("crowdsec %d: %s", resp2.StatusCode, string(body2))
		}
		return nil
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("crowdsec %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *Client) watcherToken() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.exp.Add(-30*time.Second)) {
		return c.token, nil
	}
	if c.machine == "" || c.password == "" {
		return "", fmt.Errorf("crowdsec machine credentials missing — mount local_api_credentials.yaml or set CROWDSEC_MACHINE_ID/CROWDSEC_MACHINE_PASSWORD (bouncer keys cannot delete decisions)")
	}
	payload, _ := json.Marshal(map[string]string{
		"machine_id": c.machine,
		"password":   c.password,
	})
	req, err := http.NewRequest(http.MethodPost, c.base+"/v1/watchers/login", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("crowdsec login %d: %s", resp.StatusCode, string(body))
	}
	var out struct {
		Token  string `json:"token"`
		Expire string `json:"expire"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	if out.Token == "" {
		return "", fmt.Errorf("crowdsec login returned empty token")
	}
	exp := time.Now().Add(50 * time.Minute)
	if t, err := time.Parse(time.RFC3339, out.Expire); err == nil {
		exp = t
	}
	c.token, c.exp = out.Token, exp
	return c.token, nil
}
