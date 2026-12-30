package mc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLayouts(t *testing.T) {
	dir := t.TempDir()
	if got, _ := RegionRel(dir, "world", "nether"); got != "world/DIM-1/region" {
		t.Fatal(got)
	}
	os.MkdirAll(filepath.Join(dir, "world_nether/DIM-1/region"), 0o700)
	if got, _ := RegionRel(dir, "world", "nether"); got != "world_nether/DIM-1/region" {
		t.Fatal(got)
	}
	os.MkdirAll(filepath.Join(dir, "world/dimensions/minecraft/the_nether/region"), 0o700)
	if got, _ := RegionRel(dir, "world", "nether"); got != "world/dimensions/minecraft/the_nether/region" {
		t.Fatal(got)
	}
	os.MkdirAll(filepath.Join(dir, "world/players/data"), 0o700)
	os.WriteFile(filepath.Join(dir, "world/players/data/a.dat"), nil, 0o600)
	if got := playerRel(dir, "world", "a"); got != "world/players/data/a.dat" {
		t.Fatal(got)
	}
}

func TestWithEquipment(t *testing.T) {
	item := func(id string) *tag { c := comp(); c.set("id", strTag(id)); return c }
	root, eq := comp(), comp()
	root.set("DataVersion", intTag(4325))
	eq.set("head", item("minecraft:iron_helmet"))
	eq.set("body", item("minecraft:leather"))
	root.set("equipment", eq)
	// move the helmet to the chest slot and add boots
	err := withEquipment(root, func(r *tag) error {
		inv := r.get("Inventory")
		if len(inv.list) != 1 || inv.list[0].get("Slot").num() != 103 {
			t.Fatal("helmet not merged")
		}
		inv.list[0].set("Slot", byteTag(102))
		boots := item("minecraft:iron_boots")
		boots.set("Slot", byteTag(100))
		inv.list = append(inv.list, boots)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	got := root.get("equipment")
	if got.get("head") != nil || got.get("chest").get("id").str() != "minecraft:iron_helmet" ||
		got.get("feet") == nil || got.get("body") == nil || got.get("chest").get("Slot") != nil ||
		len(root.get("Inventory").list) != 0 {
		t.Fatalf("wrong result: %v", root.plain())
	}
}
