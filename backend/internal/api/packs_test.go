package api

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func writeZip(t *testing.T, names ...string) string {
	p := filepath.Join(t.TempDir(), "m.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for _, n := range names {
		w, _ := z.Create(n)
		w.Write([]byte("x"))
	}
	z.Close()
	f.Close()
	return p
}

func TestPackPathsAndUnpackWorld(t *testing.T) {
	for _, bad := range []string{"../mods/a.jar", "/mods/a.jar", "mods/../../a", "server.properties", "mods"} {
		if packPath(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
	dst := filepath.Join(t.TempDir(), "w")
	if err := unpackWorld(writeZip(t, "Map/level.dat", "Map/region/r.0.0.mca", "readme.txt"), dst); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "region", "r.0.0.mca")); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(t.TempDir(), "w")
	if unpackWorld(writeZip(t, "level.dat", "../evil"), bad) == nil {
		t.Fatal("unsafe zip accepted")
	}
	if _, err := os.Stat(bad); err == nil {
		t.Fatal("partial world left behind")
	}
}
