package mc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseTPSAndPendingWorld(t *testing.T) {
	v, ok := ParseTPS("Target tick rate: 20.0 per second.\nAverage time per tick: 100.0ms (Target: 50.0ms)")
	if !ok || v != 10 {
		t.Fatal(v, ok)
	}
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "server.properties"), []byte("level-name=next\n"), 0o600)
	w, err := ListWorlds(d)
	if err != nil || len(w) != 1 || !w[0].Pending {
		t.Fatal(w, err)
	}
}
