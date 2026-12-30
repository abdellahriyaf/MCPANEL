package audit

import (
	"path/filepath"
	"testing"
)

// Two loggers on one file stand in for the panel and a CLI command running together.
func TestTwoWritersKeepOneChain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	a, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	a.Log("u", "one", "t", "ok", "")
	b.Log("scheduler", "two", "t", "ok", "")
	a.Log("u", "three", "t", "ok", "")
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}
