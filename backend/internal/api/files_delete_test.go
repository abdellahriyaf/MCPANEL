package api

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFileDelete(t *testing.T) {
	e := setup(t)
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep.txt")
	os.WriteFile(keep, []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(e.dir, "d", "sub"), 0o755)
	os.WriteFile(filepath.Join(e.dir, "a.txt"), []byte("x"), 0o644)
	os.Symlink(outside, filepath.Join(e.dir, "d", "out"))
	del := func(user, query string) (int, string) {
		c, csrf := e.login(t, user)
		w := e.do("DELETE", "/api/instances/s1/files?"+query, nil, c, csrf)
		return w.Code, w.Body.String()
	}
	if code, _ := del("viewer", "name=a.txt"); code != 403 {
		t.Fatal("viewer", code)
	}
	for _, q := range []string{"name=..", "name=d%2Fsub", "name=server.properties", ""} {
		if code, body := del("owner", q); code == 200 {
			t.Fatal("accepted", q, body)
		}
	}
	if code, body := del("owner", "path=d/out&name=keep.txt"); code == 200 {
		t.Fatal("followed a link", body)
	}
	// A crashed server is stopped too.
	_ = e.mock.Do(context.Background(), "mc-s1.service", "kill")
	code, body := del("owner", "name=a.txt&name=d")
	t.Log(code, body)
	if code != 200 {
		t.Fatal(code, body)
	}
	for _, p := range []string{"a.txt", "d"} {
		if _, err := os.Lstat(filepath.Join(e.dir, p)); !os.IsNotExist(err) {
			t.Fatal("still there", p)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("deleted outside the server folder", err)
	}
}
