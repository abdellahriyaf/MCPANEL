package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"mcpanel/internal/config"
	"mcpanel/internal/restic"
)

func tryLogin(e *env, remote, user, pw string) int {
	r := httptest.NewRequest("POST", "/api/login", strings.NewReader(fmt.Sprintf(`{"username":%q,"password":%q}`, user, pw)))
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = remote
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w.Code
}

// 401 means the password was checked; 429 means it was turned away first.
func TestLoginBurstChecksFive(t *testing.T) {
	e := setup(t)
	codes := make(chan int, 60)
	var wg sync.WaitGroup
	for range 60 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes <- tryLogin(e, "203.0.113.9:1000", "owner", "wrong-password-123")
		}()
	}
	wg.Wait()
	close(codes)
	checked := 0
	for c := range codes {
		if c == 401 {
			checked++
		}
	}
	if checked > 5 {
		t.Fatalf("%d passwords were checked, want at most 5", checked)
	}
	if c := tryLogin(e, "198.51.100.7:1000", "owner", "owner-password-123"); c != 200 {
		t.Fatalf("owner elsewhere was locked out: %d", c)
	}
}

func TestLoginIPv6SharesOneLimit(t *testing.T) {
	e := setup(t)
	for n := 1; n <= 5; n++ {
		tryLogin(e, fmt.Sprintf("[2001:db8:1:2::%x]:1000", n), "owner", "wrong-password-123")
	}
	if c := tryLogin(e, "[2001:db8:1:2:ffff::1]:1000", "owner", "owner-password-123"); c != 429 {
		t.Fatalf("same /64: got %d, want 429", c)
	}
	if c := tryLogin(e, "[2001:db8:1:3::1]:1000", "owner", "owner-password-123"); c != 200 {
		t.Fatalf("other /64: got %d, want 200", c)
	}
}

func TestLoginGoodSignInsDoNotLock(t *testing.T) {
	e := setup(t)
	for n := range 50 {
		if c := tryLogin(e, "203.0.113.9:1000", "owner", "owner-password-123"); c != 200 {
			t.Fatalf("sign-in %d: %d", n, c)
		}
	}
}

// Uses the real restic program on a throwaway repository.
func TestRetentionKeepsSafetySnapshots(t *testing.T) {
	bin, err := exec.LookPath("restic")
	if err != nil {
		t.Skip("restic is not installed")
	}
	e := setup(t)
	root := t.TempDir()
	pw := filepath.Join(root, "pw")
	os.WriteFile(pw, []byte("test-only"), 0o600)
	src := filepath.Join(root, "src")
	os.Mkdir(src, 0o755)
	client, err := restic.New(restic.Config{Binary: bin, Repository: filepath.Join(root, "repo"), PasswordFile: pw, CacheDir: filepath.Join(root, "cache")})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := client.Init(ctx); err != nil {
		t.Fatal(err)
	}
	backup := func(body string, extra ...string) string {
		os.WriteFile(filepath.Join(src, "f"), []byte(body), 0o644)
		b, err := client.Backup(ctx, src, append([]string{"server:s1"}, extra...)...)
		if err != nil {
			t.Fatal(err)
		}
		return b.Snapshot.ID
	}
	pre := backup("1", "pre-restore")
	mod := backup("2", "pre-mod-install")
	old := backup("3")
	newest := backup("4")
	i := e.s.instances()[0]
	i.BackupKeep = 1
	if err := e.s.retain(ctx, client, i); err != nil {
		t.Fatal(err)
	}
	list, err := client.Snapshots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, x := range list {
		ids = append(ids, x.ID)
	}
	if !slices.Contains(ids, pre) || !slices.Contains(ids, mod) || !slices.Contains(ids, newest) || slices.Contains(ids, old) {
		t.Fatalf("kept %v; want pre-restore, pre-mod-install and the newest normal backup", ids)
	}
}

func trashList(t *testing.T, e *env, c *http.Cookie) []map[string]any {
	w := e.do("GET", "/api/trash", nil, c, "")
	if w.Code != 200 {
		t.Fatalf("trash list %d %s", w.Code, w.Body)
	}
	var out []map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return out
}

func restoreItem(e *env, c *http.Cookie, csrf string, id any) *httptest.ResponseRecorder {
	return e.do("POST", fmt.Sprintf("/api/trash/%v/restore", id), map[string]bool{"confirm": true}, c, csrf)
}

func TestTrashFilesAndWorld(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	os.MkdirAll(filepath.Join(e.dir, "config"), 0o755)
	f := filepath.Join(e.dir, "config/a.txt")
	os.WriteFile(f, []byte("keep me"), 0o644)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	os.WriteFile(outside, []byte("untouched"), 0o644)
	os.Symlink(outside, filepath.Join(e.dir, "config/link"))

	if w := e.do("DELETE", "/api/instances/s1/files?path=config&name=a.txt&name=link", nil, c, csrf); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if w := e.do("POST", "/api/instances/s1/worlds/delete", map[string]any{"world": "alt", "confirm": true}, c, csrf); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	items := trashList(t, e, c)
	if len(items) != 3 {
		t.Fatal(items)
	}
	for _, it := range items {
		if it["name"] == "a.txt" {
			// A new file with the same name is never overwritten.
			os.WriteFile(f, []byte("new"), 0o644)
			if w := restoreItem(e, c, csrf, it["id"]); w.Code != 409 {
				t.Fatal("overwrite allowed", w.Code)
			}
			os.Remove(f)
			// A folder swapped for a link that leads outside is refused.
			away := t.TempDir()
			os.Rename(filepath.Join(e.dir, "config"), filepath.Join(e.dir, "config2"))
			os.Symlink(away, filepath.Join(e.dir, "config"))
			if w := restoreItem(e, c, csrf, it["id"]); w.Code != 409 {
				t.Fatal("restore escaped", w.Code)
			}
			if got, _ := os.ReadDir(away); len(got) != 0 {
				t.Fatal("wrote outside the server folder")
			}
			os.Remove(filepath.Join(e.dir, "config"))
			os.Rename(filepath.Join(e.dir, "config2"), filepath.Join(e.dir, "config"))
		}
		if w := restoreItem(e, c, csrf, it["id"]); w.Code != 200 {
			t.Fatal(it["name"], w.Code, w.Body)
		}
	}
	if b, _ := os.ReadFile(f); string(b) != "keep me" {
		t.Fatalf("got %q", b)
	}
	if _, err := os.Stat(filepath.Join(e.dir, "alt/level.dat")); err != nil {
		t.Fatal(err)
	}
	if to, _ := os.Readlink(filepath.Join(e.dir, "config/link")); to != outside {
		t.Fatal("link not restored", to)
	}
	if b, _ := os.ReadFile(outside); string(b) != "untouched" {
		t.Fatal("link target changed")
	}
}

func TestTrashNeedsOwnerAndConfirm(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	vc, _ := e.login(t, "viewer")
	if w := e.do("GET", "/api/trash", nil, vc, ""); w.Code != 403 {
		t.Fatal("viewer", w.Code)
	}
	os.WriteFile(filepath.Join(e.dir, "x"), nil, 0o644)
	e.do("DELETE", "/api/instances/s1/files?path=&name=x", nil, c, csrf)
	id := trashList(t, e, c)[0]["id"]
	p := fmt.Sprintf("/api/trash/%v", id)
	if w := e.do("DELETE", p, map[string]bool{"confirm": true}, c, ""); w.Code != 403 {
		t.Fatal("no CSRF", w.Code)
	}
	if w := e.do("DELETE", p, map[string]bool{"confirm": false}, c, csrf); w.Code != 409 {
		t.Fatal("unconfirmed", w.Code)
	}
	if w := e.do("DELETE", p, map[string]bool{"confirm": true}, c, csrf); w.Code != 200 || len(trashList(t, e, c)) != 0 {
		t.Fatal("delete", w.Code)
	}
}

func TestTrashLeftoverAndServer(t *testing.T) {
	e := setup(t)
	root := t.TempDir()
	e.s.Cfg.InstancesRoot = root
	c, csrf := e.login(t, "owner")
	os.MkdirAll(filepath.Join(root, "stray"), 0o755)
	os.MkdirAll(filepath.Join(root, "made"), 0o755)
	inst := e.s.instances()[0]
	inst.ID, inst.Name, inst.Unit, inst.Dir, inst.Managed = "made", "Made", "mcserver@made.service", filepath.Join(root, "made"), true
	if err := e.s.saveManaged([]config.Instance{inst}); err != nil {
		t.Fatal(err)
	}
	e.s.managed = []config.Instance{inst}
	if w := e.do("POST", "/api/leftovers/delete", map[string]any{"name": "stray", "confirm": true}, c, csrf); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if w := e.do("DELETE", "/api/instances/made", map[string]any{"confirm": true, "deleteFiles": true}, c, csrf); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if got := e.s.leftoverNames(); len(got) != 0 {
		t.Fatal("trash shown as a leftover", got)
	}
	for _, it := range trashList(t, e, c) {
		if w := restoreItem(e, c, csrf, it["id"]); w.Code != 200 {
			t.Fatal(it["name"], w.Code, w.Body)
		}
	}
	for _, n := range []string{"stray", "made"} {
		if _, err := os.Stat(filepath.Join(root, n)); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.s.instances()) != 2 {
		t.Fatal("server not listed again")
	}
}
