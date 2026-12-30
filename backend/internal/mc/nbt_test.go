package mc

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestReadInventory(t *testing.T) {
	d := t.TempDir()
	u := "123e4567-e89b-12d3-a456-426614174000"
	os.MkdirAll(filepath.Join(d, "world/playerdata"), 0o755)
	os.WriteFile(filepath.Join(d, "server.properties"), []byte("level-name=world\n"), 0o644)
	os.WriteFile(filepath.Join(d, "world/playerdata", u+".dat"), SamplePlayerNBT(), 0o644)
	iv, err := ReadInventory(d, u)
	if err != nil {
		t.Fatal(err)
	}
	if len(iv.Items) != 2 || iv.Items[0].ID != "minecraft:diamond_sword" || iv.Items[1].Count != 12 || iv.Items[1].Slot != 3 {
		t.Fatalf("%+v", iv.Items)
	}
	if len(iv.EnderChest) != 1 || iv.Health != 18.5 || iv.Food != 17 || iv.XPLevel != 30 {
		t.Fatalf("%+v", iv)
	}
	if _, err := ReadInventory(d, "../../etc/passwd"); err == nil {
		t.Fatal("bad uuid accepted")
	}
	if _, err := ReadInventory(d, "123e4567-e89b-12d3-a456-426614174999"); err == nil {
		t.Fatal("missing file")
	}
}

func TestNBTGarbage(t *testing.T) {
	if _, err := ParseNBT(bytes.NewReader([]byte("not gzip"))); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestCommandAllowList(t *testing.T) {
	good := []string{"list", "say hello world", "save-all", "save-all flush", "whitelist add Steve", "whitelist reload", "time set day", "weather clear", "difficulty hard", "kick Steve", "kick Steve being rude"}
	for _, g := range good {
		if ok, _ := CheckCommand(g); !ok {
			t.Errorf("should allow %q", g)
		}
	}
	bad := []string{"", "stop", "op Steve", "deop Steve", "/list", "execute as @a run say hi", "function x:y", "give @a diamond 64", "kick @a", "whitelist add @a", "say hi\nstop", "list\nstop", "time set 1000", "data modify", "ban Steve", "whitelist add Steve; stop", "gamemode creative Steve"}
	for _, b := range bad {
		if ok, _ := CheckCommand(b); ok {
			t.Errorf("should deny %q", b)
		}
	}
	if _, high := CheckCommand("kick Steve"); !high {
		t.Error("kick must need confirmation")
	}
}
