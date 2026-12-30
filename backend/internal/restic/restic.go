// Package restic integrates the official restic CLI without exposing repository secrets.
// All invocations use fixed argument vectors; passwords are provided only through a
// private password file and never appear in argv, returned errors, or API output.
package restic

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

type Config struct{ Binary, Repository, PasswordFile, CacheDir string }
type Client struct {
	cfg Config
	run func(context.Context, []string) ([]byte, error)
}
type Snapshot struct {
	ID       string    `json:"id"`
	ShortID  string    `json:"short_id"`
	Time     time.Time `json:"time"`
	Hostname string    `json:"hostname"`
	Paths    []string  `json:"paths"`
	Tags     []string  `json:"tags"`
	Summary  Summary   `json:"summary"`
}
type Summary struct {
	TotalBytesProcessed int64 `json:"total_bytes_processed"`
	TotalFilesProcessed int64 `json:"total_files_processed"`
	DataAdded           int64 `json:"data_added"`
	DataAddedPacked     int64 `json:"data_added_packed"`
}
type BackupResult struct {
	Snapshot Snapshot `json:"snapshot"`
	Bytes    int64    `json:"bytes"`
}

var idPattern = regexp.MustCompile(`^[a-fA-F0-9]{8,64}$`)

func New(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.Repository) == "" {
		return nil, errors.New("restic repository is not configured")
	}
	if !filepath.IsAbs(cfg.PasswordFile) {
		return nil, errors.New("restic passwordFile must be an absolute path")
	}
	passwordFile, err := os.OpenFile(cfg.PasswordFile, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, errors.New("restic password file is unavailable")
	}
	st, statErr := passwordFile.Stat()
	_ = passwordFile.Close()
	if statErr != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0o077 != 0 {
		return nil, errors.New("restic password file must be a regular file with permissions 0600 or stricter")
	}
	if cfg.Binary == "" {
		cfg.Binary = "restic"
	}
	if cfg.CacheDir != "" {
		if !filepath.IsAbs(cfg.CacheDir) {
			return nil, errors.New("restic cacheDir must be absolute")
		}
		if err := os.MkdirAll(cfg.CacheDir, 0o700); err != nil {
			return nil, errors.New("restic cache directory unavailable")
		}
	}
	c := &Client{cfg: cfg}
	c.run = c.exec
	return c, nil
}

func (c *Client) command(ctx context.Context, args []string) (*exec.Cmd, error) {
	binary, err := exec.LookPath(c.cfg.Binary)
	if err != nil {
		return nil, errors.New("restic executable is not installed or not in PATH")
	}
	cmd := exec.CommandContext(ctx, binary, args...)
	// Ignore ambient RESTIC_* variables. In particular, RESTIC_PASSWORD or an earlier
	// RESTIC_PASSWORD_FILE could override the configured secret file, causing the panel
	// to operate on an unexpected repository or leak an inherited secret into subprocesses.
	env := make([]string, 0, len(os.Environ())+3)
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if ok && strings.HasPrefix(key, "RESTIC_") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "RESTIC_REPOSITORY="+c.cfg.Repository, "RESTIC_PASSWORD_FILE="+c.cfg.PasswordFile,
		// A long backup must not fill the output with progress lines.
		"RESTIC_PROGRESS_FPS=0.016666")
	if c.cfg.CacheDir != "" {
		env = append(env, "RESTIC_CACHE_DIR="+c.cfg.CacheDir)
	}
	cmd.Env = env
	return cmd, nil
}

func (c *Client) exec(ctx context.Context, args []string) ([]byte, error) {
	cmd, err := c.command(ctx, args)
	if err != nil {
		return nil, err
	}
	// Bound output to avoid unbounded memory consumption from a malicious or broken binary.
	var stdout limitedBuffer
	var stderr limitedBuffer
	stdout.limit = 4 << 20
	// The finished snapshot ID is on the last line of a backup.
	stdout.tail = len(args) > 0 && args[0] == "backup"
	stderr.limit = 64 << 10
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		// Keep stdout too: a partial restic backup (exit status 3) still prints
		// the snapshot ID of the incomplete snapshot it wrote.
		if detail := errorDetail(string(stderr.buf), c.cfg.Repository); detail != "" {
			return stdout.buf, fmt.Errorf("restic command failed: %w: %s", sanitizeExit(err), detail)
		}
		return stdout.buf, fmt.Errorf("restic command failed: %w", sanitizeExit(err))
	}
	return stdout.buf, nil
}

type limitedBuffer struct {
	buf   []byte
	limit int
	tail  bool // keep the newest bytes instead of the first
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if b.tail {
		b.buf = append(b.buf, p...)
		if over := len(b.buf) - b.limit; over > 0 {
			b.buf = b.buf[:copy(b.buf, b.buf[over:])]
		}
		return n, nil
	}
	if len(b.buf) < b.limit {
		rem := b.limit - len(b.buf)
		if rem > len(p) {
			rem = len(p)
		}
		b.buf = append(b.buf, p[:rem]...)
	}
	return n, nil
}

var urlCredentials = regexp.MustCompile(`://[^/\s]*@`)

// errorDetail keeps the last few lines of restic's stderr for the server log, with the
// repository location and any URL credentials removed.
func errorDetail(stderr, repository string) string {
	if repository != "" {
		stderr = strings.ReplaceAll(stderr, repository, "<repository>")
	}
	stderr = urlCredentials.ReplaceAllString(stderr, "://<redacted>@")
	lines := strings.Split(strings.TrimSpace(stderr), "\n")
	if len(lines) > 5 {
		lines = lines[len(lines)-5:]
	}
	out := strings.Join(lines, " | ")
	if len(out) > 1000 {
		out = out[len(out)-1000:]
	}
	return out
}

func sanitizeExit(err error) error {
	var e *exec.ExitError
	if errors.As(err, &e) {
		return fmt.Errorf("exit status %d", e.ExitCode())
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("timed out")
	}
	return errors.New("could not start")
}

func (c *Client) Init(ctx context.Context) error { _, err := c.run(ctx, []string{"init"}); return err }
func (c *Client) Snapshots(ctx context.Context, tags ...string) ([]Snapshot, error) {
	args := []string{"snapshots", "--json"}
	for _, tag := range tags {
		if !validTag(tag) {
			return nil, errors.New("invalid restic tag")
		}
		args = append(args, "--tag", tag)
	}
	b, err := c.run(ctx, args)
	if err != nil {
		return nil, err
	}
	var out []Snapshot
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, errors.New("restic returned invalid snapshot metadata")
	}
	return out, nil
}
func (c *Client) Backup(ctx context.Context, dir string, tags ...string) (BackupResult, error) {
	if !filepath.IsAbs(dir) {
		return BackupResult{}, errors.New("backup directory must be absolute")
	}
	st, err := os.Lstat(dir)
	if err != nil || st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return BackupResult{}, errors.New("backup directory must be a real directory, not a symlink")
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || real != dir {
		return BackupResult{}, errors.New("backup directory path contains a symlink")
	}
	args := []string{"backup", "--json"}
	for _, tag := range tags {
		if !validTag(tag) {
			return BackupResult{}, errors.New("invalid restic tag")
		}
		args = append(args, "--tag", tag)
	}
	args = append(args, dir)
	b, err := c.run(ctx, args)
	if err != nil {
		// Restic exit status 3 ("some files could not be read") still writes a
		// snapshot with the readable files only. Remove it so an incomplete
		// snapshot is never listed, restored or picked as the newest backup.
		if id := snapshotFromOutput(b); idPattern.MatchString(id) {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			_, ferr := c.run(cleanup, []string{"forget", id})
			cancel()
			if ferr != nil {
				return BackupResult{}, fmt.Errorf("%w; partial snapshot %s could not be removed", err, id[:min(8, len(id))])
			}
			return BackupResult{}, fmt.Errorf("%w; partial snapshot %s removed", err, id[:min(8, len(id))])
		}
		return BackupResult{}, err
	}
	var snap Snapshot
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	sc.Buffer(make([]byte, 4096), 1<<20)
	for sc.Scan() {
		var row struct {
			Message    string    `json:"message"`
			SnapshotID string    `json:"snapshot_id"`
			DataAdded  int64     `json:"data_added"`
			TotalBytes int64     `json:"total_bytes_processed"`
			Time       time.Time `json:"time"`
		}
		if json.Unmarshal(sc.Bytes(), &row) == nil && row.SnapshotID != "" {
			snap.ID = row.SnapshotID
			snap.ShortID = row.SnapshotID[:min(8, len(row.SnapshotID))]
			snap.Time = row.Time
			snap.Summary.DataAdded = row.DataAdded
			snap.Summary.TotalBytesProcessed = row.TotalBytes
		}
	}
	if sc.Err() != nil || snap.ID == "" {
		return BackupResult{}, errors.New("restic did not report a completed snapshot")
	}
	return BackupResult{Snapshot: snap, Bytes: snap.Summary.TotalBytesProcessed}, nil
}

// snapshotFromOutput returns the snapshot ID from a restic --json output, if any.
func snapshotFromOutput(b []byte) string {
	id := ""
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	sc.Buffer(make([]byte, 4096), 1<<20)
	for sc.Scan() {
		var row struct {
			SnapshotID string `json:"snapshot_id"`
		}
		if json.Unmarshal(sc.Bytes(), &row) == nil && row.SnapshotID != "" {
			id = row.SnapshotID
		}
	}
	return id
}
func (c *Client) Forget(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return errors.New("invalid snapshot id")
	}
	_, err := c.run(ctx, []string{"forget", id, "--prune"})
	return err
}
func (c *Client) ApplyRetention(ctx context.Context, keepDaily, keepWeekly, keepMonthly int, tags ...string) error {
	if keepDaily < 0 || keepWeekly < 0 || keepMonthly < 0 || keepDaily+keepWeekly+keepMonthly == 0 {
		return errors.New("retention must keep at least one snapshot")
	}
	args := []string{"forget", "--prune", "--keep-daily", fmt.Sprint(keepDaily), "--keep-weekly", fmt.Sprint(keepWeekly), "--keep-monthly", fmt.Sprint(keepMonthly)}
	for _, tag := range tags {
		if !validTag(tag) {
			return errors.New("invalid restic tag")
		}
		args = append(args, "--tag", tag)
	}
	_, err := c.run(ctx, args)
	return err
}
func (c *Client) Check(ctx context.Context) error {
	_, err := c.run(ctx, []string{"check"})
	return err
}
func validTag(s string) bool {
	return len(s) > 0 && len(s) <= 64 && regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`).MatchString(s)
}

// Restore replaces a directory only after Restic has extracted the entire snapshot to a
// separate staging area and the extracted tree has been checked for symlinks/special files.
// The previous directory is retained until the new directory is in place.
func (c *Client) Restore(ctx context.Context, id, sourceDir string) error {
	_, err := c.RestoreReport(ctx, id, sourceDir)
	return err
}

// RestoreReport is Restore that also returns the shortcuts (symlinks) it left
// out because they point outside the server folder.
func (c *Client) RestoreReport(ctx context.Context, id, sourceDir string) (leftOut []string, err error) {
	err = c.restore(ctx, id, sourceDir, &leftOut)
	return leftOut, err
}

func (c *Client) restore(ctx context.Context, id, sourceDir string, leftOut *[]string) error {
	if !idPattern.MatchString(id) {
		return errors.New("invalid snapshot id")
	}
	if !filepath.IsAbs(sourceDir) || filepath.Clean(sourceDir) != sourceDir {
		return errors.New("restore directory must be a clean absolute path")
	}
	st, err := os.Lstat(sourceDir)
	if err != nil || st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return errors.New("restore target must be an existing real directory")
	}
	realTarget, err := filepath.EvalSymlinks(sourceDir)
	if err != nil || realTarget != sourceDir {
		return errors.New("restore target path contains a symlink")
	}
	parent := filepath.Dir(sourceDir)
	realParent, err := filepath.EvalSymlinks(parent)
	if err != nil || realParent != parent {
		return errors.New("restore parent path contains a symlink")
	}
	tmp, err := os.MkdirTemp(parent, ".mcpanel-restic-restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	_, err = c.run(ctx, []string{"restore", id, "--target", tmp})
	if err != nil {
		return err
	}
	relative := strings.TrimPrefix(filepath.Clean(sourceDir), string(filepath.Separator))
	restored := filepath.Join(tmp, relative)
	st, err = os.Stat(restored)
	if err != nil || !st.IsDir() {
		return errors.New("snapshot does not contain the configured server directory")
	}
	if err := filepath.Walk(restored, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			rel, err := filepath.Rel(restored, p)
			if err != nil {
				return err
			}
			if !linkStaysInside(restored, sourceDir, rel) {
				*leftOut = append(*leftOut, rel)
			}
			return nil
		}
		if !fi.Mode().IsRegular() && !fi.IsDir() {
			return fmt.Errorf("snapshot contains an unsupported filesystem entry")
		}
		return nil
	}); err != nil {
		return err
	}
	// Removed only after every link was judged against the full tree.
	for _, rel := range *leftOut {
		if err := os.Remove(filepath.Join(restored, rel)); err != nil {
			return err
		}
	}
	stageRoot, err := os.MkdirTemp(parent, ".mcpanel-restic-swap-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageRoot)
	stage := filepath.Join(stageRoot, "replacement")
	old := filepath.Join(stageRoot, "previous")
	if err := os.Rename(restored, stage); err != nil {
		return err
	}
	if err := os.Rename(sourceDir, old); err != nil {
		return err
	}
	if err := os.Rename(stage, sourceDir); err != nil {
		_ = os.Rename(old, sourceDir)
		return err
	}
	if d, err := os.Open(parent); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// Dump writes one folder of a snapshot to w as a ZIP, without unpacking it on disk.
func (c *Client) Dump(ctx context.Context, id, dir string, w io.Writer) error {
	if !idPattern.MatchString(id) || !filepath.IsAbs(dir) {
		return errors.New("invalid snapshot")
	}
	cmd, err := c.command(ctx, []string{"dump", "--archive", "zip", id, dir})
	if err != nil {
		return err
	}
	stderr := limitedBuffer{limit: 64 << 10}
	cmd.Stdout, cmd.Stderr = w, &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("restic dump failed: %w: %s", sanitizeExit(err), errorDetail(string(stderr.buf), c.cfg.Repository))
	}
	return nil
}

// KeepLast keeps exactly the newest n snapshots with these tags.
func (c *Client) KeepLast(ctx context.Context, n int, tags ...string) error {
	if n < 1 {
		return errors.New("retention must keep at least one snapshot")
	}
	args := []string{"forget", "--prune", "--keep-last", fmt.Sprint(n)}
	for _, tag := range tags {
		if !validTag(tag) {
			return errors.New("invalid restic tag")
		}
		args = append(args, "--tag", tag)
	}
	_, err := c.run(ctx, args)
	return err
}

// linkStaysInside follows the symlink at root/rel one step at a time and reports
// whether it can never leave the server folder. finalDir is where root will live.
func linkStaysInside(root, finalDir, rel string) bool {
	todo := strings.Split(filepath.ToSlash(rel), "/")
	var done []string
	for hops := 0; len(todo) > 0; {
		part := todo[0]
		todo = todo[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if len(done) == 0 {
				return false
			}
			done = done[:len(done)-1]
			continue
		}
		p := filepath.Join(root, filepath.Join(done...), part)
		st, err := os.Lstat(p)
		if err != nil || st.Mode()&os.ModeSymlink == 0 {
			done = append(done, part) // a missing target is harmless
			continue
		}
		if hops++; hops > 40 {
			return false
		}
		target, err := os.Readlink(p)
		if err != nil {
			return false
		}
		if filepath.IsAbs(target) {
			inner := strings.TrimPrefix(target, finalDir+"/")
			if target == finalDir {
				inner = ""
			} else if inner == target {
				return false
			}
			target, done = inner, nil
		}
		todo = append(strings.Split(target, "/"), todo...)
	}
	return true
}
