package api

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrimCache(t *testing.T) {
	root := t.TempDir()
	put := func(p string) string {
		p = filepath.Join(root, p)
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, make([]byte, 10), 0o600)
		return p
	}
	old, same, keep := put("a/r.png"), put("b/old.png"), put("b/new.png")
	trimCache(root, keep, 20)
	if _, err := os.Stat(old); err == nil {
		t.Fatal("other world should go first")
	}
	if _, err := os.Stat(same); err != nil {
		t.Fatal(err)
	}
	trimCache(root, keep, 0)
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("the new picture must stay")
	}
}
