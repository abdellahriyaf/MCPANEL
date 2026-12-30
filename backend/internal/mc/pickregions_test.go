package mc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPickRegionsSkipsEmptyFolder(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "world/dimensions/minecraft/the_end/region"), 0o755)
	p := filepath.Join(d, "world_the_end/DIM1/region")
	os.MkdirAll(p, 0o755)
	os.WriteFile(filepath.Join(p, "r.0.0.mca"), make([]byte, 8192), 0o644)
	if got, _ := RegionRel(d, "world", "end"); got != "world_the_end/DIM1/region" {
		t.Fatal(got)
	}
}
