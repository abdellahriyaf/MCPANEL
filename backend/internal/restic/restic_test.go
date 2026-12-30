package restic

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testClient(t *testing.T) *Client {
	t.Helper()
	pw := filepath.Join(t.TempDir(), "pw")
	if err := os.WriteFile(pw, []byte("test secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := New(Config{Repository: "/tmp/restic-test", PasswordFile: pw})
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func TestNewRequiresPrivatePasswordFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "pw")
	os.WriteFile(p, []byte("x"), 0o644)
	if _, err := New(Config{Repository: "r", PasswordFile: p}); err == nil {
		t.Fatal("accepted world-readable password file")
	}
}
func TestBackupSnapshotsRetentionAndDeleteArguments(t *testing.T) {
	c := testClient(t)
	var calls [][]string
	c.run = func(_ context.Context, a []string) ([]byte, error) {
		calls = append(calls, append([]string{}, a...))
		if a[0] == "backup" {
			return []byte("{\"message_type\":\"summary\",\"snapshot_id\":\"abcdef012345\",\"total_bytes_processed\":128}\n"), nil
		}
		if a[0] == "snapshots" {
			var x = []Snapshot{{ID: "abcdef012345", ShortID: "abcdef01", Time: time.Now(), Tags: []string{"server:main"}}}
			b, _ := json.Marshal(x)
			return b, nil
		}
		return []byte("ok"), nil
	}
	dir := t.TempDir()
	b, err := c.Backup(context.Background(), dir, "mcpanel", "server:main")
	if err != nil || b.Snapshot.ID != "abcdef012345" || b.Bytes != 128 {
		t.Fatal(b, err)
	}
	if _, err := c.Snapshots(context.Background(), "server:main"); err != nil {
		t.Fatal(err)
	}
	if err := c.ApplyRetention(context.Background(), 7, 4, 12, "server:main"); err != nil {
		t.Fatal(err)
	}
	if err := c.Forget(context.Background(), "abcdef012345"); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 4 || !strings.Contains(strings.Join(calls[2], " "), "--keep-daily 7") {
		t.Fatalf("calls: %#v", calls)
	}
}
func TestBackupRemovesPartialSnapshot(t *testing.T) {
	c := testClient(t)
	var calls [][]string
	c.run = func(_ context.Context, a []string) ([]byte, error) {
		calls = append(calls, append([]string{}, a...))
		if a[0] == "backup" {
			return []byte("{\"message_type\":\"summary\",\"snapshot_id\":\"abcdef0123456789\"}\n"), errors.New("restic command failed: exit status 3: permission denied")
		}
		return []byte("ok"), nil
	}
	_, err := c.Backup(context.Background(), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "permission denied") || !strings.Contains(err.Error(), "partial snapshot abcdef01 removed") {
		t.Fatal(err)
	}
	if len(calls) != 2 || strings.Join(calls[1], " ") != "forget abcdef0123456789" {
		t.Fatalf("calls: %#v", calls)
	}
}

func TestBackupReportsUnremovedPartialSnapshot(t *testing.T) {
	c := testClient(t)
	c.run = func(_ context.Context, a []string) ([]byte, error) {
		if a[0] == "backup" {
			return []byte("{\"message_type\":\"summary\",\"snapshot_id\":\"abcdef0123456789\"}\n"), errors.New("exit status 3")
		}
		return nil, errors.New("forget failed")
	}
	if _, err := c.Backup(context.Background(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "could not be removed") {
		t.Fatal(err)
	}
}

func TestBackupFailureWithoutSnapshotDoesNotForget(t *testing.T) {
	c := testClient(t)
	calls := 0
	c.run = func(_ context.Context, a []string) ([]byte, error) {
		calls++
		return []byte("{\"message_type\":\"status\"}\n"), errors.New("exit status 1")
	}
	if _, err := c.Backup(context.Background(), t.TempDir()); err == nil || calls != 1 {
		t.Fatal(err, calls)
	}
}

func TestRestoreStagesAndReplacesOnlyAfterValidation(t *testing.T) {
	c := testClient(t)
	parent := t.TempDir()
	target := filepath.Join(parent, "server")
	os.Mkdir(target, 0o700)
	os.WriteFile(filepath.Join(target, "old"), []byte("old"), 0o600)
	c.run = func(_ context.Context, a []string) ([]byte, error) {
		if a[0] != "restore" {
			t.Fatalf("unexpected %v", a)
		}
		var dest string
		for i := range a {
			if a[i] == "--target" {
				dest = a[i+1]
			}
		}
		rel := strings.TrimPrefix(target, "/")
		full := filepath.Join(dest, rel)
		os.MkdirAll(full, 0o700)
		return []byte("ok"), nil
	}
	if err := c.Restore(context.Background(), "abcdef012345", target); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, "old")); !os.IsNotExist(err) {
		t.Fatal("old data remained")
	}
}
func TestRestoreLeavesOutOutsideSymlinks(t *testing.T) {
	c := testClient(t)
	parent := t.TempDir()
	target := filepath.Join(parent, "server")
	os.Mkdir(target, 0o700)
	c.run = func(_ context.Context, a []string) ([]byte, error) {
		var dest string
		for i := range a {
			if a[i] == "--target" {
				dest = a[i+1]
			}
		}
		full := filepath.Join(dest, strings.TrimPrefix(target, "/"))
		os.MkdirAll(full, 0o700)
		os.Symlink("/etc/passwd", filepath.Join(full, "evil"))
		return []byte("ok"), nil
	}
	left, err := c.RestoreReport(context.Background(), "abcdef012345", target)
	if err != nil || len(left) != 1 || left[0] != "evil" {
		t.Fatalf("left=%v err=%v", left, err)
	}
	if _, err := os.Lstat(filepath.Join(target, "evil")); !os.IsNotExist(err) {
		t.Fatal("outside link was restored")
	}
}

func TestNewRejectsSymlinkedPasswordFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real-password")
	if err := os.WriteFile(target, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "password-link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := New(Config{Repository: "repo", PasswordFile: link}); err == nil {
		t.Fatal("accepted symlinked Restic password file")
	}
}
