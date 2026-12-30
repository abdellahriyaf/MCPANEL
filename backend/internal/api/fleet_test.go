package api

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPStdioReadOnly(t *testing.T) {
	e := setup(t)
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize"}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_servers","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"power","arguments":{"id":"s1"}}}`,
		`not json`,
	}, "\n")
	var out bytes.Buffer
	if err := e.s.ServeStdio(context.Background(), strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	o := out.String()
	for _, want := range []string{"tail_logs", "S1", "isError", "parse error"} {
		if !strings.Contains(o, want) {
			t.Fatalf("missing %q in %s", want, o)
		}
	}
	if strings.Count(o, "\n") != 5 { // 5 replies, none for the notification
		t.Fatalf("unexpected reply count: %s", o)
	}
	for _, bad := range []string{"start", "stop", "restart", "console"} {
		for _, tl := range mcpTools {
			if tl["name"] == bad {
				t.Fatalf("write tool %s exposed", bad)
			}
		}
	}
}

func TestInstanceCreateEditDelete(t *testing.T) {
	e := setup(t)
	e.s.Cfg.InstancesRoot = filepath.Join(e.s.Cfg.DataDir, "new")
	c, csrf := e.login(t, "owner")
	body := map[string]any{"id": "creative", "name": "Creative", "mcVersion": "1.21.1"}
	if w := e.do("POST", "/api/instances", body, c, csrf); w.Code != 201 {
		t.Fatalf("create %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(e.s.Cfg.InstancesRoot, "creative", "logs")); err != nil {
		t.Fatal("logs folder not created")
	}
	if _, err := os.Stat(filepath.Join(e.s.Cfg.InstancesRoot, "creative", "mods")); !os.IsNotExist(err) {
		t.Fatal("auto-detected server creation should not assume a mods folder")
	}
	if w := e.do("POST", "/api/instances", body, c, csrf); w.Code != 409 {
		t.Fatalf("duplicate %d", w.Code)
	}
	if w := e.do("POST", "/api/instances", map[string]any{"id": "../x", "name": "x", "mcVersion": "1.21.1"}, c, csrf); w.Code != 422 {
		t.Fatalf("bad id %d", w.Code)
	}
	if w := e.do("PATCH", "/api/instances/creative", map[string]any{"name": "Creative 2", "backupKeep": 3}, c, csrf); w.Code != 200 {
		t.Fatalf("patch %d %s", w.Code, w.Body)
	}
	if w := e.do("PATCH", "/api/instances/creative", map[string]any{"mcVersion": "banana"}, c, csrf); w.Code != 422 {
		t.Fatalf("bad version %d", w.Code)
	}
	if w := e.do("PATCH", "/api/instances/s1", map[string]any{"name": "Hacked"}, c, csrf); w.Code != 403 {
		t.Fatalf("config-file server must be read-only: %d", w.Code)
	}
	// survives a restart
	e.s.managed = nil
	if err := e.s.LoadManaged(); err != nil || len(e.s.instances()) != 2 {
		t.Fatalf("reload: %v %d", err, len(e.s.instances()))
	}
	if w := e.do("DELETE", "/api/instances/creative", map[string]any{}, c, csrf); w.Code != 428 && w.Code != 409 {
		t.Fatalf("delete needs confirmation: %d", w.Code)
	}
	if w := e.do("DELETE", "/api/instances/s1", map[string]any{"confirm": true}, c, csrf); w.Code != 403 {
		t.Fatalf("config-file delete %d", w.Code)
	}
	if w := e.do("DELETE", "/api/instances/creative", map[string]any{"confirm": true}, c, csrf); w.Code != 200 {
		t.Fatalf("delete %d %s", w.Code, w.Body)
	}
	if _, err := os.Stat(filepath.Join(e.s.Cfg.InstancesRoot, "creative")); err != nil {
		t.Fatal("files must be kept on disk")
	}
	v, vcsrf := e.login(t, "viewer")
	if w := e.do("POST", "/api/instances", body, v, vcsrf); w.Code != 403 {
		t.Fatalf("viewer create %d", w.Code)
	}
}

func TestCreateOffWithoutRoot(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	if w := e.do("POST", "/api/instances", map[string]any{"id": "a", "name": "A", "mcVersion": "1.21.1"}, c, csrf); w.Code != 409 {
		t.Fatalf("%d", w.Code)
	}
}

func TestHealthAndParsers(t *testing.T) {
	e := setup(t)
	c, _ := e.login(t, "owner")
	if w := e.do("GET", "/api/health", nil, c, ""); w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("memTotalKB")) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if l := ParseLoadavg("0.52 0.40 0.30 1/200 999"); l[0] != 0.52 || l[2] != 0.30 {
		t.Fatal(l)
	}
	if tot, av := ParseMeminfo("MemTotal:  8000 kB\nMemFree: 1 kB\nMemAvailable:  4000 kB\n"); tot != 8000 || av != 4000 {
		t.Fatal(tot, av)
	}
}

func TestItemAssetsSafe(t *testing.T) {
	e := setup(t)
	os.MkdirAll(filepath.Join(e.s.Cfg.DataDir, "items"), 0o755)
	os.WriteFile(filepath.Join(e.s.Cfg.DataDir, "items", "diamond_sword.png"), []byte("png"), 0o644)
	os.WriteFile(filepath.Join(e.s.Cfg.DataDir, "items", "Bad Name.png"), []byte("x"), 0o644)
	c, _ := e.login(t, "viewer")
	if w := e.do("GET", "/api/item-assets", nil, c, ""); !bytes.Contains(w.Body.Bytes(), []byte("diamond_sword")) || bytes.Contains(w.Body.Bytes(), []byte("Bad")) {
		t.Fatalf("%s", w.Body)
	}
	if w := e.do("GET", "/api/item-assets/diamond_sword.png", nil, c, ""); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("%d", w.Code)
	}
	if w := e.do("GET", "/api/item-assets/..%2Fusers.json", nil, c, ""); w.Code != 404 {
		t.Fatalf("traversal %d", w.Code)
	}
}

func TestInstanceCreateRejectsSymlinkedRoot(t *testing.T) {
	e := setup(t)
	target := filepath.Join(e.s.Cfg.DataDir, "outside")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(e.s.Cfg.DataDir, "linked-root")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	e.s.Cfg.InstancesRoot = link
	c, csrf := e.login(t, "owner")
	w := e.do("POST", "/api/instances", map[string]any{"id": "escape", "name": "Escape", "mcVersion": "1.21.1"}, c, csrf)
	if w.Code != 500 {
		t.Fatalf("symlinked root status=%d body=%s", w.Code, w.Body)
	}
	if _, err := os.Lstat(filepath.Join(target, "escape")); !os.IsNotExist(err) {
		t.Fatalf("created files through symlink root: %v", err)
	}
}

func TestLoadManagedRejectsCollisionWithConfiguredServer(t *testing.T) {
	e := setup(t)
	conflict := []map[string]string{{
		"id": "s1", "name": "Duplicate ID", "unit": "mc-other.service",
		"dir": filepath.Join(e.dir, "other"), "logFile": "latest.log",
		"mcVersion": "1.21.1", "loader": "fabric",
	}}
	if err := e.s.Store.PutSetting("managed_instances", conflict); err != nil {
		t.Fatal(err)
	}
	if err := e.s.LoadManaged(); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("expected duplicate server inventory error, got %v", err)
	}
	if len(e.s.managed) != 0 {
		t.Fatalf("invalid inventory partially loaded: %#v", e.s.managed)
	}
}

func TestInstanceCreateAllowsAutoDetection(t *testing.T) {
	e := setup(t)
	e.s.Cfg.InstancesRoot = filepath.Join(e.s.Cfg.DataDir, "instances")
	c, csrf := e.login(t, "owner")
	w := e.do("POST", "/api/instances", map[string]any{"id": "auto", "name": "Auto"}, c, csrf)
	if w.Code != 201 {
		t.Fatalf("auto-detect create %d %s", w.Code, w.Body)
	}
	instances := e.s.instances()
	for _, i := range instances {
		if i.ID == "auto" && (i.Loader != "" || i.MCVersion != "") {
			t.Fatalf("auto instance unexpectedly pinned: %+v", i)
		}
	}
}
