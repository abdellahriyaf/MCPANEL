package api

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"mcpanel/internal/restic"
)

func TestCloudSection(t *testing.T) {
	hide := func(string) (string, error) { return "hidden", nil }
	got, err := cloudSection("mega", map[string]string{"user": "a@b.c", "pass": "secret"}, hide)
	if err != nil || strings.Contains(got, "secret") || !strings.Contains(got, "type = mega") || !strings.Contains(got, "hard_delete = true") {
		t.Fatal(got, err)
	}
	if b2, err := cloudSection("b2", map[string]string{"account": "id", "key": "key"}, hide); err != nil || !strings.Contains(b2, "hard_delete = true") {
		t.Fatal(b2, err)
	}
	if dr, err := cloudSection("dropbox", map[string]string{"token": "{}"}, hide); err != nil || strings.Contains(dr, "hard_delete") {
		t.Fatal(dr, err)
	}
	for _, bad := range []map[string]string{{}, {"token": "x\ntype = local"}} {
		if _, err := cloudSection("google", bad, hide); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestPickCloudSnapshot(t *testing.T) {
	early := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	list := []restic.Snapshot{
		{ID: "aaaaaaaa11111111", ShortID: "aaaaaaaa", Time: early},
		{ID: "bbbbbbbb22222222", ShortID: "bbbbbbbb", Time: early.Add(time.Hour)},
	}
	if s, ok := pickCloudSnapshot(list, ""); !ok || s.ShortID != "bbbbbbbb" {
		t.Fatal("latest", s, ok)
	}
	if s, ok := pickCloudSnapshot(list, "aaaaaaaa"); !ok || s.ID != "aaaaaaaa11111111" {
		t.Fatal("by short id", s, ok)
	}
	if _, ok := pickCloudSnapshot(list, "cccccccc"); ok {
		t.Fatal("unknown id accepted")
	}
	if _, ok := pickCloudSnapshot(nil, ""); ok {
		t.Fatal("empty list accepted")
	}
}

func TestSafetyBackupMessage(t *testing.T) {
	denied := safetyBackupMessage(errors.New("restic command failed: exit status 3: open /srv/x/world/playerdata/a.dat: permission denied"))
	if !strings.Contains(denied, "permission denied") || !strings.Contains(denied, "nothing was changed") {
		t.Fatal(denied)
	}
	other := safetyBackupMessage(errors.New("exit status 1"))
	if other != "could not save a safety backup; nothing was changed" {
		t.Fatal(other)
	}
}

func TestCloudUploadRefusesEmptyOrMissingLocalRepo(t *testing.T) {
	e := setup(t)
	conf := "[google]\ntype = alias\nremote = /tmp/cloud-test-remote\n"
	if err := os.WriteFile(filepath.Join(e.s.Cfg.DataDir, "rclone.conf"), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(e.s.Cfg.DataDir, "backup-repo")
	e.s.Cfg.ResticRepository = filepath.Join(repo, "missing")
	if err := e.s.cloudUpload(); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing repo accepted: %v", err)
	}
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	e.s.Cfg.ResticRepository = repo
	if err := e.s.cloudUpload(); err == nil || !strings.Contains(err.Error(), "not an initialized") {
		t.Fatalf("empty repo accepted: %v", err)
	}
	write := func(rel string, data []byte) {
		t.Helper()
		p := filepath.Join(repo, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("config", []byte(`{"version":2}`))
	write("keys/abc", []byte("key"))
	write("data/00/pack", []byte("data"))
	if err := e.s.cloudUpload(); err == nil || !strings.Contains(err.Error(), "no snapshots") {
		t.Fatalf("repo without snapshots accepted: %v", err)
	}
	write("snapshots/def", []byte(`{"id":"def"}`))
	if err := checkBackupRepo(repo, true); err != nil {
		t.Fatalf("valid repo refused: %v", err)
	}
	// A fresh repository is valid for a safety backup even before its first snapshot.
	os.RemoveAll(filepath.Join(repo, "snapshots"))
	if err := checkBackupRepo(repo, false); err != nil {
		t.Fatalf("fresh repo refused for restore: %v", err)
	}
	e.s.Cfg.ResticRepository = "relative/repo"
	if err := checkBackupRepo(e.s.Cfg.ResticRepository, true); err == nil {
		t.Fatal("relative repo accepted")
	}
}

func TestCloudRestoreGuards(t *testing.T) {
	e := setup(t)
	c, csrf := e.login(t, "owner")
	viewer, vcsrf := e.login(t, "viewer")
	if w := e.do("POST", "/api/instances/s1/backups/from-cloud", map[string]any{"provider": "google", "confirm": true}, viewer, vcsrf); w.Code != 403 {
		t.Fatal("viewer", w.Code)
	}
	if w := e.do("POST", "/api/instances/s1/backups/from-cloud", map[string]any{"provider": "google"}, c, csrf); w.Code != 409 || !strings.Contains(w.Body.String(), "confirmation_required") {
		t.Fatal("confirm", w.Code, w.Body)
	}
	if w := e.do("POST", "/api/instances/s1/backups/from-cloud", map[string]any{"provider": "nope", "confirm": true}, c, csrf); w.Code != 422 {
		t.Fatal("unknown provider", w.Code, w.Body)
	}
	if w := e.do("POST", "/api/instances/s1/backups/from-cloud", map[string]any{"provider": "mega", "confirm": true}, c, csrf); w.Code != 422 {
		t.Fatal("not connected", w.Code, w.Body)
	}
}
