package protections

import (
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

func UpdateCrowdSecHub(container string) (string, error) {
	if container == "" {
		container = "gate-crowdsec"
	}
	if _, err := os.Stat("/var/run/docker.sock"); err != nil {
		return "", fmt.Errorf("docker.sock not mounted — cannot update CrowdSec hub from API")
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
