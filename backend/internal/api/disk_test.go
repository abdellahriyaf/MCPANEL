package api

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUploadRefusedWhenDiskIsLow(t *testing.T) {
	old := diskReserve
	diskReserve = 1 << 60
	defer func() { diskReserve = old }()
	e := setup(t)
	c, csrf := e.login(t, "owner")
	w := e.do("POST", "/api/instances/s1/upload?name=big.bin", "data", c, csrf)
	if w.Code != 507 {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "big.bin")); !os.IsNotExist(err) {
		t.Fatal("a refused upload left a file")
	}
}
