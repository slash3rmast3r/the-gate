package protections

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// The OWASP CRS used to be downloaded here, unpacked into a bind mount and
// reloaded by Traefik's Coraza WASM plugin. That whole path is gone: the rule
// set now ships inside the owasp/modsecurity-crs sidecar images, so its version
// is the image tag and there is nothing to fetch, unpack or keep in sync.
//
// Removing it also removed a failure mode. The downloader resolved its version
// at runtime from a file that was not mounted into the container, fell back to
// a hardcoded constant, and reinstalled an older rule set on every cycle —
// quietly undoing a rule-set bump made in the repo. See the 0.5.9 notes.

// ErrHubUpdateUnavailable means this deployment cannot refresh the Hub from
// the API: the default image has neither the Docker socket nor docker-cli, on
// purpose (socket access is host root). That is a configuration, not a
// failure, so callers should report it as such and point at
// scripts/update-hub.*, instead of alerting on every cycle.
var ErrHubUpdateUnavailable = errors.New("CrowdSec Hub updates from the UI are disabled in this deployment (no Docker socket). " +
	"The Hub is refreshed by scripts/update-hub.sh / update-hub.ps1 (daily job) and on every CrowdSec restart; " +
	"to enable this button use docker-compose.hub-update.yml")

// HubUpdateAvailable reports whether UpdateCrowdSecHub can work here: the
// socket must be mounted and docker-cli present (hub-update image target).
func HubUpdateAvailable() bool {
	if _, err := os.Stat("/var/run/docker.sock"); err != nil {
		return false
	}
	_, err := exec.LookPath("docker")
	return err == nil
}

func UpdateCrowdSecHub(container string) (string, error) {
	if container == "" {
		container = "gate-crowdsec"
	}
	if !HubUpdateAvailable() {
		return "", ErrHubUpdateUnavailable
	}
	out1, err := exec.Command("docker", "exec", container, "cscli", "hub", "update").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("hub update: %v (%s)", err, strings.TrimSpace(string(out1)))
	}
	out2, err := exec.Command("docker", "exec", container, "cscli", "hub", "upgrade").CombinedOutput()
	msg := strings.TrimSpace(string(out1) + "\n" + string(out2))
	if err != nil {
		return msg, fmt.Errorf("hub upgrade: %v (%s)", err, msg)
	}
	return "CrowdSec hub updated/upgraded:\n" + msg, nil
}
