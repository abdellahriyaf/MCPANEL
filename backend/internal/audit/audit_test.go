package audit

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHashChainPersistsAndDetectsTampering(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	l.Log("owner", "login", "", "ok", "")
	l.Log("owner", "server.stop", "main", "ok", "unit=minecraft-main.service")
	head := l.Head()
	if len(head) != 64 {
		t.Fatalf("unexpected chain head %q", head)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	l, err = Open(path)
	if err != nil {
		t.Fatalf("valid chain did not reopen: %v", err)
	}
	if l.Head() != head {
		t.Fatalf("head changed across restart: %s != %s", l.Head(), head)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}

	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		t.Fatal("missing audit record")
	}
	line := strings.Replace(sc.Text(), `"user":"owner"`, `"user":"attacker"`, 1)
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "hash") {
		t.Fatalf("tampered log accepted: %v", err)
	}
}

func TestLegacyPrefixAnchoredBeforeNewChain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	legacy := `{"time":"2026-01-01T00:00:00Z","user":"owner","action":"legacy","target":"","outcome":"ok","detail":"old"}`
	if err := os.WriteFile(path, []byte(legacy+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	l.Log("owner", "new", "", "ok", "")
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	l, err = Open(path)
	if err != nil {
		t.Fatalf("mixed legacy/hash chain failed: %v", err)
	}
	defer l.Close()
	if len(l.Head()) != 64 {
		t.Fatalf("invalid chain head: %s", l.Head())
	}
	lines, err := Tail(path, 2)
	if err != nil || len(lines) != 2 {
		t.Fatalf("tail: %v %v", lines, err)
	}
	var rec auditRecord
	if err := json.Unmarshal([]byte(lines[1]), &rec); err != nil || rec.Hash == "" || rec.PrevHash == "" {
		t.Fatalf("new line not chained: %+v %v", rec, err)
	}
}

func TestAuditRetriesAfterTemporaryWriteError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.Log("owner", "before", "", "ok", "")
	orig := syncFile
	defer func() { syncFile = orig }()
	syncFile = func(*os.File) error { return errors.New("temporary disk error") }
	l.Log("owner", "failed-write", "", "ok", "")
	lines, err := Tail(path, 10)
	if err != nil || len(lines) != 1 || !strings.Contains(lines[0], `"action":"before"`) {
		t.Fatalf("failed write was left in the file: %v %v", lines, err)
	}
	syncFile = orig
	l.Log("owner", "after", "", "ok", "")
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	l, err = Open(path)
	if err != nil {
		t.Fatalf("audit log did not recover after a temporary write error: %v", err)
	}
	defer l.Close()
	lines, err = Tail(path, 10)
	if err != nil || len(lines) != 2 || !strings.Contains(lines[1], `"action":"after"`) {
		t.Fatalf("later audit write was dropped: %v %v", lines, err)
	}
	var rec auditRecord
	if err := json.Unmarshal([]byte(lines[1]), &rec); err != nil || rec.Hash == "" {
		t.Fatalf("later line not chained: %+v %v", rec, err)
	}
}

func TestTailCompleteLinesBeyond128KiB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	var b strings.Builder
	const count = 3000
	for i := 0; i < count; i++ {
		fmt.Fprintf(&b, "line-%05d-%s\n", i, strings.Repeat("x", 90))
	}
	if b.Len() <= 128*1024 {
		t.Fatal("test data too small")
	}
	full := b.String()
	if err := os.WriteFile(path, []byte(full), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err := Tail(path, 5000)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) == 0 || len(lines) >= count {
		t.Fatalf("unexpected window line count %d", len(lines))
	}
	for i, line := range lines {
		if !strings.HasPrefix(line, fmt.Sprintf("line-%05d-", count-len(lines)+i)) || len(line) != len(fmt.Sprintf("line-%05d-%s", i, strings.Repeat("x", 90))) {
			t.Fatalf("line %d is partial or out of order: %q", i, line)
		}
	}
	limited, err := Tail(path, 3)
	if err != nil || len(limited) != 3 || limited[2] != strings.TrimRight(lines[len(lines)-1], "\n") {
		t.Fatalf("tail limit: %v %v", limited, err)
	}
	// A partial last line (for example a write in progress) must not be returned.
	partial := full + `{"time":"2026`
	if err := os.WriteFile(path, []byte(partial), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err = Tail(path, 5000)
	if err != nil || len(lines) == 0 || strings.Contains(lines[len(lines)-1], `{"time"`) {
		t.Fatalf("partial trailing line returned: err=%v last=%q", err, lines[len(lines)-1])
	}
	// A line longer than the window with no newline must not crash or return junk.
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 200*1024)), 0o600); err != nil {
		t.Fatal(err)
	}
	if lines, err := Tail(path, 5); err != nil || len(lines) != 0 {
		t.Fatalf("long unterminated line: %v %v", lines, err)
	}
}

func TestAuditRejectsCorruptJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.log")
	if err := os.WriteFile(path, []byte("not-json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("corrupt audit file was accepted")
	}
}
