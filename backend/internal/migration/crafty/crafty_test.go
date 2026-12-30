package crafty

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func setupRoots(t *testing.T) (string, string, string) {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "crafty-staging")
	target := filepath.Join(base, "panel-servers")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "server-a")
	if err := os.Mkdir(src, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "server.properties"), []byte("level-name=world\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "eula.txt"), []byte("eula=true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "fabric-server-mc.1.21.1-loader.0.19.3-launcher.1.0.1.jar"), []byte("jar"), 0o600); err != nil {
		t.Fatal(err)
	}
	world := filepath.Join(src, "world")
	if err := os.Mkdir(world, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(world, "level.dat"), []byte("world"), 0o600); err != nil {
		t.Fatal(err)
	}
	return root, target, src
}

func TestDryRunDiscoversFabricCandidateWithoutMutation(t *testing.T) {
	root, target, src := setupRoots(t)
	report, err := DryRun(root, target)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Candidates) != 1 {
		t.Fatalf("candidates=%d", len(report.Candidates))
	}
	c := report.Candidates[0]
	if !c.Importable || c.Loader != "fabric" || c.MinecraftVersion != "1.21.1" {
		t.Fatalf("unexpected candidate: %+v", c)
	}
	if _, err := os.Stat(filepath.Join(src, "server.properties")); err != nil {
		t.Fatal("dry run mutated source:", err)
	}
}

func TestImportCopiesAndPreservesSource(t *testing.T) {
	root, target, src := setupRoots(t)
	dest, err := Import(context.Background(), root, target, "server-a", "server-a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(src, "server.properties")); err != nil {
		t.Fatal("source was removed", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "world", "level.dat")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "mcpanel-migration.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "source-only.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Import(context.Background(), root, target, "server-a", "server-a"); err == nil {
		t.Fatal("expected overwrite refusal")
	}
}

func TestImportRejectsTraversalAndSymlink(t *testing.T) {
	root, target, src := setupRoots(t)
	if _, err := Import(context.Background(), root, target, "../outside", "oops"); err == nil {
		t.Fatal("expected traversal rejection")
	}
	if err := os.Symlink(filepath.Join(src, "server.properties"), filepath.Join(src, "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := Import(context.Background(), root, target, "server-a", "server-a"); err == nil {
		t.Fatal("expected symlink rejection")
	}
}
