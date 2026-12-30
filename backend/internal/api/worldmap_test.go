package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorldMapEndpoints(t *testing.T) {
	e := setup(t)
	if r := e.do("GET", "/api/instances/s1/map", nil, nil, ""); r.Code != 401 {
		t.Fatal("login required", r.Code)
	}
	c, _ := e.login(t, "viewer")
	region := filepath.Join(e.dir, "world", "region")
	os.MkdirAll(region, 0o755)
	os.WriteFile(filepath.Join(region, "r.0.0.mca"), make([]byte, 8192), 0o644)
	if r := e.do("GET", "/api/instances/s1/map", nil, c, ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"x":0`) {
		t.Fatal(r.Code, r.Body)
	}
	for i := 0; i < 2; i++ { // drawn, then served from the cache
		r := e.do("GET", "/api/instances/s1/map/tile?x=0&z=0", nil, c, "")
		if r.Code != 200 || !strings.HasPrefix(r.Body.String(), "\x89PNG") {
			t.Fatal(r.Code)
		}
	}
	if m, _ := filepath.Glob(filepath.Join(e.s.Cfg.DataDir, "map/v3/s1/*/r.0.0.png")); len(m) != 1 {
		t.Fatal("tile not cached", m)
	}
	if r := e.do("GET", "/api/instances/s1/map/tile?x=0&z=0&biomes=1", nil, c, ""); r.Code != 200 || !strings.HasPrefix(r.Body.String(), "\x89PNG") {
		t.Fatal("biome tile", r.Code)
	}
	if m, _ := filepath.Glob(filepath.Join(e.s.Cfg.DataDir, "map/v3/s1/*/biomes4/*/r.0.0.png")); len(m) != 1 {
		t.Fatal("biome tile not cached", m)
	}
	for y := 0; y < keptLevels+4; y++ {
		if r := e.do("GET", fmt.Sprintf("/api/instances/s1/map/tile?x=0&z=0&y=%d", y), nil, c, ""); r.Code != 200 {
			t.Fatal(y, r.Code)
		}
	}
	if m, _ := filepath.Glob(filepath.Join(e.s.Cfg.DataDir, "map/v3/s1/*/y*")); len(m) != keptLevels {
		t.Fatal("old levels must be removed", m)
	}
	for q, code := range map[string]int{"x=1&z=0": 404, "x=../a&z=0": 400, "x=0&z=0&y=../1": 400, "x=0&z=0&y=99999": 400} {
		if r := e.do("GET", "/api/instances/s1/map/tile?"+q, nil, c, ""); r.Code != code {
			t.Error(q, r.Code)
		}
	}
}
