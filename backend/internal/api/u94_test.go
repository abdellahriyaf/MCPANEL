package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// While another operation holds the server, file saves, deletes and inventory
// edits must be refused and change nothing.
func TestFileAndInventoryEditsRespectServerLock(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	p := filepath.Join(e.dir, "note.txt")
	os.WriteFile(p, []byte("old"), 0o644)
	unlock, err := e.s.lockServer("s1")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	for _, q := range []struct {
		method, url string
		body        any
	}{
		{"PUT", "/api/instances/s1/files?path=note.txt", map[string]any{"text": "new"}},
		{"DELETE", "/api/instances/s1/files?path=&name=note.txt", nil},
		{"POST", "/api/instances/s1/players/00000000-0000-0000-0000-000000000001/inventory", map[string]any{"slot": 0, "id": "stone", "count": 1}},
	} {
		w := e.do(q.method, q.url, q.body, c, csrf)
		if w.Code != 409 || !strings.Contains(w.Body.String(), "another operation") {
			t.Fatalf("%s %s: %d %s", q.method, q.url, w.Code, w.Body)
		}
	}
	if b, _ := os.ReadFile(p); string(b) != "old" {
		t.Fatalf("file changed: %q", b)
	}
}
