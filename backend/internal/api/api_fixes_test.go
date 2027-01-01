package api

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogFileOpensOnceInsideLogs(t *testing.T) {
	e := setup(t)
	c, _ := e.login(t, "owner")
	logs := filepath.Join(e.dir, "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logs, "latest.log"), []byte("hello from the log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	get := func(name string) *response {
		w := e.do("GET", "/api/instances/s1/logfile?name="+url.QueryEscape(name), nil, c, "")
		return &response{w.Code, w.Body.String()}
	}
	if r := get("latest.log"); r.code != 200 || !strings.Contains(r.body, "hello from the log") {
		t.Fatalf("regular log: %d %s", r.code, r.body)
	}
	if err := os.Mkdir(filepath.Join(logs, "folder.log"), 0o755); err != nil {
		t.Fatal(err)
	}
	if r := get("folder.log"); r.code != 404 {
		t.Fatalf("directory as log: %d %s", r.code, r.body)
	}
	if r := get("nope.log"); r.code != 404 {
		t.Fatalf("missing log: %d %s", r.code, r.body)
	}
	if r := get("latest.txt"); r.code != 404 {
		t.Fatalf("wrong suffix: %d %s", r.code, r.body)
	}
	// A symlink in the logs folder that points outside the server must not be read.
	outside := filepath.Join(t.TempDir(), "secret.log")
	if err := os.WriteFile(outside, []byte("outside secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(logs, "evil.log")); err != nil {
		t.Skipf("cannot make symlinks on this system: %v", err)
	}
	if r := get("evil.log"); r.code != 404 || strings.Contains(r.body, "outside secret") {
		t.Fatalf("symlink outside logs was read: %d %s", r.code, r.body)
	}
	// A name with a folder component is refused rather than followed.
	for _, name := range []string{"../logs/latest.log", "sub/latest.log", `sub\latest.log`} {
		if r := get(name); r.code != 404 {
			t.Fatalf("path name %q: %d %s", name, r.code, r.body)
		}
	}
}

type response struct {
	code int
	body string
}

func TestPackRollbackReportsFilesLeftBehind(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "removed.jar")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	leftDir := filepath.Join(dir, "stuck")
	if err := os.MkdirAll(filepath.Join(leftDir, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "already-gone.jar")
	left := rollbackAdded(
		[]string{file, leftDir, missing},
		[]string{"mods/removed.jar", "mods/stuck", "mods/already-gone.jar"},
	)
	if len(left) != 1 || left[0] != "mods/stuck" {
		t.Fatalf("leftovers: %v", left)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("removed file still exists: %v", err)
	}
	msg := rollbackMessage("mods/new.jar", left)
	if !strings.Contains(msg, "mods/new.jar") || !strings.Contains(msg, "mods/stuck") || !strings.Contains(msg, "left behind") {
		t.Fatalf("message: %q", msg)
	}
	if strings.Contains(msg, "mods/removed.jar") {
		t.Fatalf("removed file named as leftover: %q", msg)
	}
	clean := rollbackMessage("mods/new.jar", nil)
	if clean != "could not write mods/new.jar; the new files were removed" {
		t.Fatalf("clean message: %q", clean)
	}
	if clean := rollbackMessage("mods/new.jar", []string{}); clean != "could not write mods/new.jar; the new files were removed" {
		t.Fatalf("empty leftover message: %q", clean)
	}
}

func TestPlainFileErrorHidesRawFileErrors(t *testing.T) {
	pe := &fs.PathError{Op: "open", Path: "/srv/secret/world.dat", Err: os.ErrPermission}
	for _, err := range []error{
		pe,
		fmt.Errorf("wrapped: %w", pe),
		&os.LinkError{Op: "rename", Old: "/a", New: "/b", Err: os.ErrPermission},
		&os.SyscallError{Syscall: "write", Err: errors.New("bad file descriptor")},
	} {
		got := plainFileError(err, "could not do the thing")
		if got != "could not do the thing" {
			t.Fatalf("raw error leaked for %T: %q", err, got)
		}
		if strings.Contains(got, "/srv/secret") || strings.Contains(got, "wrapped") {
			t.Fatalf("raw detail leaked: %q", got)
		}
	}
	if got := plainFileError(errors.New("that file name is not allowed"), "fallback"); got != "that file name is not allowed" {
		t.Fatalf("plain message changed: %q", got)
	}
	if got := plainFileError(nil, "fallback"); got != "" {
		t.Fatalf("nil error: %q", got)
	}
}
