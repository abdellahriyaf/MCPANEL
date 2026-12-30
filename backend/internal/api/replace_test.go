package api

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplaceUpload(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	i := e.s.instances()[0]
	p := filepath.Join(i.Dir, "a.dat")
	if err := os.WriteFile(p, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	send := func(name string) int {
		r := httptest.NewRequest("POST", "/api/instances/"+i.ID+"/upload?replace=1&name="+name, strings.NewReader("new"))
		r.AddCookie(c)
		r.Header.Set("X-CSRF-Token", csrf)
		w := httptest.NewRecorder()
		e.s.Handler().ServeHTTP(w, r)
		return w.Code
	}
	if code := send("a.dat"); code != 200 {
		t.Fatal(code)
	}
	got, _ := os.ReadFile(p)
	old, _ := os.ReadFile(p + ".bak")
	if string(got) != "new" || string(old) != "old" {
		t.Fatalf("got %q, bak %q", got, old)
	}
	if send("missing.dat") != 404 {
		t.Fatal("replaced a file that does not exist")
	}
}
