package mc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewWorld(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "server.properties"), []byte("level-name=world\n"), 0o600)
	os.Mkdir(filepath.Join(d, "world"), 0o700)
	if NewWorld(d, "world") == nil || NewWorld(d, "../x") == nil {
		t.Fatal("accepted a bad name")
	}
	if err := NewWorld(d, "second"); err != nil {
		t.Fatal(err)
	}
	p, _ := ReadProperties(d)
	if p["level-name"] != "second" {
		t.Fatal(p)
	}
}
