package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFilesStayInsideServerFolder(t *testing.T) {
	e := setup(t)
	os.Symlink(filepath.Dir(e.dir), filepath.Join(e.dir, "out"))
	viewer, _ := e.login(t, "viewer")
	if w := e.do("GET", "/api/instances/s1/files?path=server.properties", nil, viewer, ""); w.Code != 403 || strings.Contains(w.Body.String(), "motd") {
		t.Fatal("viewer read a file", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/instances/s1/files", nil, viewer, ""); w.Code != 200 {
		t.Fatal("viewer cannot list", w.Code)
	}
	c, _ := e.login(t, "owner")
	get := func(p string) (int, string) {
		w := e.do("GET", "/api/instances/s1/files?path="+p, nil, c, "")
		return w.Code, w.Body.String()
	}
	if code, body := get("server.properties"); code != 200 || !strings.Contains(body, "motd=x") {
		t.Fatal(code, body)
	}
	if code, _ := get("out/a.log"); code != 404 {
		t.Fatal("symlink escape", code)
	}
	if _, body := get("../.."); !strings.Contains(body, "server.properties") {
		t.Fatal("dot-dot must stay at the server root", body)
	}
}

func TestFileSaveNeedsOwnerAndKeepsBackup(t *testing.T) {
	e := setup(t)
	f := filepath.Join(e.dir, "a.txt")
	os.WriteFile(f, []byte("old"), 0o644)
	put := func(user string) int {
		c, csrf := e.login(t, user)
		return e.do("PUT", "/api/instances/s1/files?path=a.txt", map[string]string{"text": "new"}, c, csrf).Code
	}
	if code := put("viewer"); code != 403 {
		t.Fatal("viewer", code)
	}
	code := put("owner")
	got, _ := os.ReadFile(f)
	bak, _ := os.ReadFile(f + ".bak")
	if code == 200 && (string(got) != "new" || string(bak) != "old") {
		t.Fatal("bad save", string(got), string(bak))
	}
	if code != 200 && code != 409 {
		t.Fatal(code)
	}
}
