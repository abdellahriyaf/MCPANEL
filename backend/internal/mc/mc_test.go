package mc

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T) string {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "server.properties"), []byte("# c\nmotd=hi\nlevel-name=world\nserver-port=25565\n"), 0o644)
	for _, w := range []string{"world", "other"} {
		os.MkdirAll(filepath.Join(d, w), 0o755)
		os.WriteFile(filepath.Join(d, w, "level.dat"), nil, 0o644)
	}
	return d
}

func TestSafeJoinTraversal(t *testing.T) {
	d := fixture(t)
	outside := t.TempDir()
	os.Symlink(outside, filepath.Join(d, "link"))
	for _, bad := range []string{"../x", "a/../../x", "/etc/passwd", "link/secret", ""} {
		if _, err := SafeJoin(d, bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := SafeJoin(d, "logs/latest.log"); err != nil {
		t.Fatal(err)
	}
}

func TestPropertiesValidationAndPreserve(t *testing.T) {
	d := fixture(t)
	if err := SetProperties(d, map[string]string{"motd": "a\nop=evil"}); err == nil {
		t.Fatal("newline injection accepted")
	}
	if err := SetProperties(d, map[string]string{"server-port": "1"}); err == nil {
		t.Fatal("non-editable key accepted")
	}
	if err := SetProperties(d, map[string]string{"max-players": "99999"}); err == nil {
		t.Fatal("range accepted")
	}
	if err := SetProperties(d, map[string]string{"motd": "Hello", "pvp": "false"}); err != nil {
		t.Fatal(err)
	}
	p, _ := ReadProperties(d)
	if p["motd"] != "Hello" || p["pvp"] != "false" || p["server-port"] != "25565" {
		t.Fatal(p)
	}
}

func TestWorlds(t *testing.T) {
	d := fixture(t)
	if err := SwitchWorld(d, "../world"); err == nil {
		t.Fatal("traversal name accepted")
	}
	if err := SwitchWorld(d, "missing"); err == nil {
		t.Fatal("missing world accepted")
	}
	if err := SwitchWorld(d, "other"); err != nil {
		t.Fatal(err)
	}
	ws, _ := ListWorlds(d)
	for _, w := range ws {
		if w.Name == "other" != w.Active {
			t.Fatal(ws)
		}
	}
}

func TestPropertiesRejectSymlinkDestination(t *testing.T) {
	d := t.TempDir()
	outside := filepath.Join(t.TempDir(), "properties")
	if err := os.WriteFile(outside, []byte("motd=outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(d, "server.properties")); err != nil {
		t.Fatal(err)
	}
	if err := SetProperties(d, map[string]string{"motd": "changed"}); err == nil {
		t.Fatal("symlinked properties file accepted")
	}
	b, err := os.ReadFile(outside)
	if err != nil || string(b) != "motd=outside\n" {
		t.Fatal("symlink target was modified", err, string(b))
	}
}

// The walk itself follows no link, which is what defeats a swap made after the check.
func TestOpenDoesNotFollowSwappedLinks(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	os.WriteFile(filepath.Join(out, "f"), []byte("outside"), 0o600)
	os.Symlink(out, filepath.Join(root, "dir"))
	os.Symlink(filepath.Join(out, "f"), filepath.Join(root, "file"))
	for _, p := range []string{"dir/f", "file"} {
		if f, err := openNoSymlinks(root, filepath.Join(root, p), os.O_RDONLY); err == nil {
			f.Close()
			t.Fatal("followed", p)
		}
		if f, _, err := OpenInside(root, p, os.O_RDONLY); err == nil {
			f.Close()
			t.Fatal("escaped", p)
		}
	}
	if _, err := OpenDir(filepath.Join(root, "dir")); err == nil {
		t.Fatal("pinned a link")
	}
	// Links that stay inside the server folder keep working.
	os.MkdirAll(filepath.Join(root, "real/sub"), 0o700)
	os.WriteFile(filepath.Join(root, "real/sub/a"), []byte("in"), 0o600)
	os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "alias"))
	f, _, err := openRegular(root, "alias/sub/a", os.O_RDONLY)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if b, _ := io.ReadAll(f); string(b) != "in" {
		t.Fatal(string(b))
	}
}

func TestVeryLargeWorldIsCapped(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "world/region"), 0o700)
	b := make([]byte, 8192)
	for x := 0; x < MaxRegions+20; x++ {
		if err := os.WriteFile(filepath.Join(d, fmt.Sprintf("world/region/r.%d.0.mca", x)), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, got, err := ListRegions(d)
	if err != nil || len(got) != MaxRegions || got[0].X != 0 || got[len(got)-1].X != MaxRegions-1 {
		t.Fatal(len(got), err)
	}
}
