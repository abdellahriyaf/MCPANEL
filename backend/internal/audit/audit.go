// Package audit writes an append-only, hash-chained JSONL audit trail. Callers must never pass secrets.
package audit

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

var genesisHash = func() string {
	sum := sha256.Sum256([]byte("mcpanel-audit-v1-genesis"))
	return hex.EncodeToString(sum[:])
}()

type EventStore interface {
	AddAuditEvent(time.Time, string, string, string, string, string) error
}

type auditRecord struct {
	Time     string `json:"time"`
	User     string `json:"user"`
	Action   string `json:"action"`
	Target   string `json:"target"`
	Outcome  string `json:"outcome"`
	Detail   string `json:"detail"`
	PrevHash string `json:"prevHash,omitempty"`
	Hash     string `json:"hash,omitempty"`
}

type hashPayload struct {
	Time     string `json:"time"`
	User     string `json:"user"`
	Action   string `json:"action"`
	Target   string `json:"target"`
	Outcome  string `json:"outcome"`
	Detail   string `json:"detail"`
	PrevHash string `json:"prevHash"`
}

type Logger struct {
	mu   sync.Mutex
	f    *os.File
	db   EventStore
	head string
	path string
	size int64 // file size that head corresponds to
}

// syncFile can be replaced in tests to simulate a temporary disk error.
var syncFile = func(f *os.File) error { return f.Sync() }

func recordHash(r auditRecord) string {
	payload := hashPayload{Time: r.Time, User: r.User, Action: r.Action, Target: r.Target, Outcome: r.Outcome, Detail: r.Detail, PrevHash: r.PrevHash}
	b, _ := json.Marshal(payload)
	sum := sha256.Sum256(append([]byte("mcpanel-audit-record-v1\x00"), b...))
	return hex.EncodeToString(sum[:])
}

// legacyStep anchors an unchained pre-upgrade line into the first new hash-chain
// entry. It does not retroactively prove the integrity of that legacy prefix.
func legacyStep(previous string, line []byte) string {
	h := sha256.New()
	io.WriteString(h, "mcpanel-audit-legacy-prefix-v1\x00")
	io.WriteString(h, previous)
	h.Write([]byte{0})
	h.Write(line)
	return hex.EncodeToString(h.Sum(nil))
}

func loadHead(path string) (string, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) {
		return genesisHash, nil
	}
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "", errors.New("audit log is not a regular file")
	}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1<<20)
	previous := genesisHash
	chainStarted := false
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := append([]byte(nil), scanner.Bytes()...)
		if len(strings.TrimSpace(string(line))) == 0 {
			return "", fmt.Errorf("audit log contains an empty line at %d", lineNo)
		}
		var rec auditRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			return "", fmt.Errorf("audit log JSON is corrupt at line %d: %w", lineNo, err)
		}
		if rec.Hash == "" && rec.PrevHash == "" {
			if chainStarted {
				return "", fmt.Errorf("unchained audit line appears after hash chain at line %d", lineNo)
			}
			previous = legacyStep(previous, line)
			continue
		}
		if rec.Hash == "" || rec.PrevHash == "" {
			return "", fmt.Errorf("incomplete audit hash fields at line %d", lineNo)
		}
		if rec.PrevHash != previous {
			return "", fmt.Errorf("audit hash chain link mismatch at line %d", lineNo)
		}
		if expected := recordHash(rec); rec.Hash != expected {
			return "", fmt.Errorf("audit record hash mismatch at line %d", lineNo)
		}
		previous = rec.Hash
		chainStarted = true
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read audit log: %w", err)
	}
	return previous, nil
}

func Open(path string) (*Logger, error) { return OpenWithStore(path, nil) }

func OpenWithStore(path string, db EventStore) (*Logger, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if st, err := os.Lstat(path); err == nil {
		if !st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0 {
			return nil, os.ErrPermission
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return nil, err
	}
	// Hold the lock so another process cannot be halfway through a line while we verify.
	l := &Logger{f: f, db: db, path: path, size: -1}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	if err := l.refresh(); err != nil {
		f.Close()
		return nil, fmt.Errorf("verify audit log: %w", err)
	}
	return l, nil
}

// refresh re-reads and re-verifies the chain if another process changed the file.
// The caller must hold the file lock.
func (l *Logger) refresh() error {
	st, err := l.f.Stat()
	if err != nil {
		return err
	}
	if st.Size() == l.size {
		return nil
	}
	head, err := loadHead(l.path)
	if err != nil {
		return err
	}
	l.head, l.size = head, st.Size()
	return nil
}

func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.f.Close()
}

// Head returns the current verified chain head for periodic off-host export.
func (l *Logger) Head() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.head
}

func (l *Logger) Log(user, action, target, outcome, detail string) {
	if len(detail) > 200 {
		detail = detail[:200]
	}
	now := time.Now().UTC()
	l.mu.Lock()
	defer l.mu.Unlock()
	// A failed write is not permanent: retry on the next call, and never leave a
	// partial or unsynced line in the file for refresh/loadHead to trip over.
	rollback := func(size int64) {
		_ = l.f.Truncate(size)
		_ = l.f.Sync()
	}
	// The panel and CLI commands share this file: lock it, then chain to its real last line.
	if err := syscall.Flock(int(l.f.Fd()), syscall.LOCK_EX); err != nil {
		return
	}
	defer syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	if err := l.refresh(); err != nil {
		return
	}
	rec := auditRecord{Time: now.Format(time.RFC3339), User: user, Action: action, Target: target, Outcome: outcome, Detail: detail, PrevHash: l.head}
	rec.Hash = recordHash(rec)
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	st, err := l.f.Stat()
	if err != nil {
		return
	}
	line := append(b, '\n')
	n, writeErr := l.f.Write(line)
	if writeErr != nil || n != len(line) {
		rollback(st.Size())
		return
	}
	if err := syncFile(l.f); err != nil {
		rollback(st.Size())
		return
	}
	l.head, l.size = rec.Hash, st.Size()+int64(len(line))
	if l.db != nil {
		_ = l.db.AddAuditEvent(now, user, action, target, outcome, detail)
	}
}

// Tail returns the last n complete lines of the audit file (reads at most 128 KiB).
// A line cut by the start of the window or a partial last line is left out, so
// every returned line is complete JSON.
func Tail(path string, n int) ([]string, error) {
	if n < 1 {
		return []string{}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("audit log is not a regular file")
	}
	const window = 128 * 1024
	size := st.Size()
	off := size - window
	if off < 0 {
		off = 0
	}
	midLine := false
	if off > 0 {
		var prev [1]byte
		if _, err := f.ReadAt(prev[:], off-1); err != nil {
			return nil, err
		}
		midLine = prev[0] != '\n'
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(f, window))
	if err != nil {
		return nil, err
	}
	if midLine {
		// The window starts in the middle of a line. Drop that partial line.
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			return []string{}, nil
		}
		b = b[i+1:]
	}
	if len(b) > 0 && b[len(b)-1] != '\n' {
		// An unfinished last line (for example a write in progress) is not a record.
		i := bytes.LastIndexByte(b, '\n')
		if i < 0 {
			return []string{}, nil
		}
		b = b[:i+1]
	}
	lines := strings.Split(strings.TrimRight(string(b), "\r\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return []string{}, nil
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}
