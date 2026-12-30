package api

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Uses a real restic repository; skipped where restic is not installed.
func TestBackupDownloadAndLimit(t *testing.T) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("restic not installed")
	}
	e := setup(t)
	root := t.TempDir()
	pass := filepath.Join(root, "pass")
	os.WriteFile(pass, []byte("test-password"), 0o600)
	e.s.Cfg.ResticRepository, e.s.Cfg.ResticPasswordFile = filepath.Join(root, "repo"), pass
	e.s.Cfg.ResticCacheDir = filepath.Join(root, "cache")
	client, err := e.s.resticClient()
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Init(context.Background()); err != nil {
		t.Fatal(err)
	}
	c, csrf := e.login(t, "owner")
	if w := e.do("PUT", "/api/instances/s1/backups/keep", map[string]int{"keep": 2}, c, csrf); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	for range 3 {
		if w := e.do("POST", "/api/instances/s1/backups", map[string]any{}, c, csrf); w.Code != 201 {
			t.Fatal(w.Code, w.Body)
		}
	}
	list, _ := client.Snapshots(context.Background(), "server:s1")
	if len(list) != 2 {
		t.Fatal("limit not applied", len(list))
	}
	url := "/api/instances/s1/backups/" + list[0].ShortID + "/download"
	viewer, _ := e.login(t, "viewer")
	if w := e.do("GET", url, nil, viewer, ""); w.Code != 403 {
		t.Fatal("viewer", w.Code)
	}
	w := e.do("GET", url, nil, c, "")
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if w.Code != 200 || err != nil {
		t.Fatal(w.Code, err, w.Body.Len())
	}
	found := ""
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, "world/level.dat") {
			found = f.Name
		}
	}
	t.Log(found, len(z.File))
	if found == "" {
		t.Fatal("world missing from download")
	}
}
