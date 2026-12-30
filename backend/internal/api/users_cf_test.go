package api

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"mcpanel/internal/curseforge"
)

func TestStaffAccounts(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	add := func(name, role string, fresh bool) int {
		return e.do("POST", "/api/users", map[string]any{"name": name, "password": "owner-password-123", "role": role, "new": fresh}, c, csrf).Code
	}
	if code := add("sam", "staff", true); code != 200 {
		t.Fatal(code)
	}
	if add("sam", "staff", true) == 200 || add("owner", "viewer", false) == 200 || add("eve", "owner", true) == 200 || add("a,b", "staff", true) == 200 {
		t.Fatal("accepted a bad account")
	}
	if u, _ := e.s.Store.Get("sam"); u.Role != "staff" {
		t.Fatal("role", u.Role)
	}
	sc, scsrf := e.login(t, "sam")
	if w := e.do("GET", "/api/users", nil, sc, ""); w.Code != 403 {
		t.Fatal("staff listed accounts", w.Code)
	}
	if w := e.do("POST", "/api/instances/s1/power", map[string]any{"action": "start"}, sc, scsrf); w.Code >= 300 {
		t.Fatal("staff cannot start", w.Code, w.Body)
	}
	if w := e.do("POST", "/api/instances/s1/power", map[string]any{"action": "kill", "confirm": true}, sc, scsrf); w.Code != 403 {
		t.Fatal("staff killed", w.Code)
	}
	if w := e.do("DELETE", "/api/instances/s1/files?name=server.properties", nil, sc, scsrf); w.Code != 403 {
		t.Fatal("staff deleted", w.Code)
	}
	if code := add("sam", "viewer", false); code != 200 {
		t.Fatal(code)
	}
	if w := e.do("GET", "/api/instances", nil, sc, ""); w.Code != 401 {
		t.Fatal("old session still works", w.Code)
	}
	if w := e.do("DELETE", "/api/users/owner", nil, c, csrf); w.Code == 200 {
		t.Fatal("removed owner")
	}
	if w := e.do("DELETE", "/api/users/sam", nil, c, csrf); w.Code != 200 {
		t.Fatal(w.Code)
	}
}

// A fake CurseForge and a real restic repository.
func TestCurseForgeInstall(t *testing.T) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic not installed")
	}
	e := setup(t)
	root := t.TempDir()
	pass := filepath.Join(root, "pass")
	os.WriteFile(pass, []byte("test-password"), 0o600)
	e.s.Cfg.ResticRepository, e.s.Cfg.ResticPasswordFile = filepath.Join(root, "repo"), pass
	e.s.Cfg.ResticCacheDir = filepath.Join(root, "cache")
	rc, _ := e.s.resticClient()
	if err := rc.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum([]byte("jar"))
	const key = "abcdefghijklmnopqrstuvwxyz"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/dl/") {
			if r.Header.Get("x-api-key") != "" {
				t.Error("key sent to download host")
			}
			w.Write([]byte("jar"))
			return
		}
		name, deps := "main.jar", `[{"modId":2,"relationType":3}]`
		if r.URL.Path == "/mods/2/files" {
			name, deps = "dep.jar", "[]"
		}
		fmt.Fprintf(w, `{"data":[{"id":1,"fileName":%q,"downloadUrl":%q,"fileLength":3,"releaseType":1,"hashes":[{"value":%q,"algo":1}],"dependencies":%s}]}`, name, srv.URL+"/dl/"+name, hex.EncodeToString(sum[:]), deps)
	}))
	defer srv.Close()
	e.s.CurseForge = &curseforge.Client{Base: srv.URL, AllowHost: strings.TrimPrefix(srv.URL, "http://")}
	c, csrf := e.login(t, "owner")
	if w := e.do("PUT", "/api/curseforge", map[string]string{"key": key}, c, csrf); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if w := e.do("GET", "/api/curseforge", nil, c, ""); strings.Contains(w.Body.String(), key) {
		t.Fatal("key returned")
	}
	w := e.do("POST", "/api/instances/s1/curseforge/install", map[string]any{"mod": 1, "type": "mod", "confirm": true}, c, csrf)
	if w.Code != 201 {
		t.Fatal(w.Code, w.Body)
	}
	for _, n := range []string{"main.jar", "dep.jar"} {
		if _, err := os.Stat(filepath.Join(e.dir, "mods", n)); err != nil {
			t.Fatal(err)
		}
	}
}
