package restic

import (
	"strings"
	"testing"
)

func TestErrorDetail(t *testing.T) {
	got := errorDetail("open /srv/x/level.dat: permission denied\nrest:https://me:secret@host/ failed\n", "/var/backups/repo")
	if !strings.Contains(got, "permission denied") || strings.Contains(got, "secret") {
		t.Fatalf("unexpected detail: %q", got)
	}
}
