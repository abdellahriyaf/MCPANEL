package restic

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Real restic: a folder with shortcuts is backed up and restored.
func TestSymlinkBackupRoundTrip(t *testing.T) {
	bin, err := exec.LookPath("restic")
	if err != nil {
		t.Skip("restic not installed")
	}
	root, _ := filepath.EvalSymlinks(t.TempDir())
	dir, pass := filepath.Join(root, "server"), filepath.Join(root, "pass")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "sub"), 0o700))
	must(os.WriteFile(pass, []byte("x"), 0o600))
	must(os.WriteFile(filepath.Join(dir, "a"), []byte("hello"), 0o600))
	links := map[string]string{
		"rel": "a", "abs": filepath.Join(dir, "a"), "sub/up": "../a", "dangling": "nothing",
		"out": "/etc/passwd", "climb": "../pass", "chain": "out", "trick": "sub/root/../pass", "sub/root": "..",
	}
	for name, to := range links {
		must(os.Symlink(to, filepath.Join(dir, name)))
	}
	c, err := New(Config{Binary: bin, Repository: filepath.Join(root, "repo"), PasswordFile: pass, CacheDir: filepath.Join(root, "cache")})
	must(err)
	must(c.Init(context.Background()))
	b, err := c.Backup(context.Background(), dir)
	must(err)
	left, err := c.RestoreReport(context.Background(), b.Snapshot.ID, dir)
	must(err)
	if len(left) != 4 {
		t.Fatalf("left out %v, want out, climb, chain, trick", left)
	}
	for _, name := range []string{"rel", "abs", "sub/up"} {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != "hello" {
			t.Fatalf("%s: %q %v", name, got, err)
		}
	}
	for _, name := range []string{"out", "climb", "chain", "trick"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("%s was restored", name)
		}
	}
}
