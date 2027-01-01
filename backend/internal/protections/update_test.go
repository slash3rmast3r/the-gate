package protections

import (
	"errors"
	"os"
	"testing"
)

// Without the socket (the default deployment) the Hub update must report the
// typed "unavailable" error, so the API answers 409 and the auto-update loop
// skips quietly instead of alerting on every cycle.
func TestUpdateCrowdSecHubWithoutSocket(t *testing.T) {
	if _, err := os.Stat("/var/run/docker.sock"); err == nil {
		t.Skip("docker.sock present in the test environment")
	}
	if HubUpdateAvailable() {
		t.Fatal("HubUpdateAvailable() = true without a socket")
	}
	_, err := UpdateCrowdSecHub("")
	if !errors.Is(err, ErrHubUpdateUnavailable) {
		t.Fatalf("err = %v, want ErrHubUpdateUnavailable", err)
	}
}
