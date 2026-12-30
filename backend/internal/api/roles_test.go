package api

import (
	"os"
	"path/filepath"
	"testing"

	"mcpanel/internal/store"
)

func TestViewerCannotSeeLogsAndStaffCan(t *testing.T) {
	e := setup(t)
	if err := os.MkdirAll(filepath.Join(e.dir, "logs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.dir, "latest.log"), []byte("[12:00:00] [Server thread/INFO]: hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The log file view reads from logs/, the tail from the configured path.
	if err := os.WriteFile(filepath.Join(e.dir, "logs", "latest.log"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	owner, _ := e.s.Store.Get("owner")
	if err := e.s.Store.Put(store.User{Name: "sam", PassHash: owner.PassHash, Role: "staff"}); err != nil {
		t.Fatal(err)
	}
	viewer, _ := e.login(t, "viewer")
	for _, path := range []string{
		"/api/instances/s1/logs?lines=10",
		"/api/instances/s1/logfile?name=latest.log",
		"/api/instances/s1/logs/stream",
	} {
		if w := e.do("GET", path, nil, viewer, ""); w.Code != 403 {
			t.Fatalf("viewer %s: got %d %s", path, w.Code, w.Body)
		}
	}
	staff, _ := e.login(t, "sam")
	for _, path := range []string{
		"/api/instances/s1/logs?lines=10",
		"/api/instances/s1/logfile?name=latest.log",
	} {
		if w := e.do("GET", path, nil, staff, ""); w.Code != 200 {
			t.Fatalf("staff %s: got %d %s", path, w.Code, w.Body)
		}
	}
}

func TestOnlyOwnerCanInstallContent(t *testing.T) {
	e := setup(t)
	owner, _ := e.s.Store.Get("owner")
	if err := e.s.Store.Put(store.User{Name: "sam", PassHash: owner.PassHash, Role: "staff"}); err != nil {
		t.Fatal(err)
	}
	staff, scsrf := e.login(t, "sam")
	viewer, vcsrf := e.login(t, "viewer")
	routes := []struct{ method, path string }{
		{"POST", "/api/instances/s1/mods"},
		{"POST", "/api/instances/s1/modpacks"},
		{"POST", "/api/instances/s1/curseforge/install"},
		{"DELETE", "/api/instances/s1/datapacks"},
	}
	for _, rt := range routes {
		if w := e.do(rt.method, rt.path, map[string]any{"confirm": true}, staff, scsrf); w.Code != 403 {
			t.Fatalf("staff %s %s: got %d %s", rt.method, rt.path, w.Code, w.Body)
		}
		if w := e.do(rt.method, rt.path, map[string]any{"confirm": true}, viewer, vcsrf); w.Code != 403 {
			t.Fatalf("viewer %s %s: got %d %s", rt.method, rt.path, w.Code, w.Body)
		}
	}
}
