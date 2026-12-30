// Package compat drives the panel's own item code against a real throwaway
// server. It does nothing unless scripts/item-tests.sh sets COMPAT_DIR.
package compat

import (
	"os"
	"testing"

	"mcpanel/internal/mc"
)

func TestLive(t *testing.T) {
	dir, uuid, step := os.Getenv("COMPAT_DIR"), os.Getenv("COMPAT_UUID"), os.Getenv("COMPAT_STEP")
	if dir == "" {
		t.Skip("run scripts/item-tests.sh")
	}
	how := mc.ItemReplace
	switch os.Getenv("COMPAT_HOW") {
	case "replaceitem":
		how = mc.ReplaceItem
	case "replaceitemslot":
		how = mc.ReplaceItemSlot
	}
	has := func(slot int, id string, count int) {
		t.Helper()
		iv, err := mc.ReadInventory(dir, uuid)
		if err != nil {
			t.Fatal("panel cannot read the player file: ", err)
		}
		for _, it := range iv.Items {
			if it.Slot == slot && it.ID == id && it.Count == count {
				return
			}
		}
		t.Fatalf("panel reads %+v, wanted %d %s in slot %d", iv.Items, count, id, slot)
	}
	switch step {
	case "give":
		if online, _ := mc.PlayerOnline(dir, uuid); !online {
			t.Fatal("panel does not see the player online")
		}
		if err := mc.SetSlot(dir, uuid, 0, false, "minecraft:diamond", 5, how); err != nil {
			t.Fatal("give failed: ", err)
		}
	case "edit":
		has(0, "minecraft:diamond", 5)
		e := mc.Edit{Path: []int{1}, ID: "minecraft:golden_apple", Count: 3}
		if err := mc.EditFile(dir, uuid, e, t.TempDir()); err != nil {
			t.Fatal("offline edit failed: ", err)
		}
		has(1, "minecraft:golden_apple", 3)
	case "reread":
		has(0, "minecraft:diamond", 5)
		has(1, "minecraft:golden_apple", 3)
	default:
		t.Fatal("unknown step")
	}
}
