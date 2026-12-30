package api

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFolderUpload(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	i := e.s.instances()[0]
	send := func(sub string) int {
		r := httptest.NewRequest("POST", "/api/instances/"+i.ID+"/upload?name=a.txt&sub="+sub, strings.NewReader("x"))
		r.AddCookie(c)
		r.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		e.s.Handler().ServeHTTP(w, r)
		return w.Code
	}
	if code := send("world/region"); code != 200 {
		t.Fatal(code)
	}
	if _, err := os.Stat(filepath.Join(i.Dir, "world", "region", "a.txt")); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(i.Dir, "link")); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"..", "a/../../b", "/etc", "link", "link/x"} {
		if send(bad) == 200 {
			t.Fatal("accepted " + bad)
		}
	}
	if left, _ := os.ReadDir(outside); len(left) != 0 {
		t.Fatal("wrote outside the server folder")
	}
}
