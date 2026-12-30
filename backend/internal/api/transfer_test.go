package api

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInsideRefusesEscape(t *testing.T) {
	d := t.TempDir()
	os.Symlink(filepath.Dir(d), filepath.Join(d, "out"))
	if _, ok := inside(d, "out"); ok {
		t.Fatal("symlink escape")
	}
	if _, ok := inside(d, "../.."); !ok {
		t.Fatal("dot-dot must resolve to the root")
	}
}
