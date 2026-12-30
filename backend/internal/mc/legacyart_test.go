package mc

import "testing"

func TestLegacyArt(t *testing.T) {
	it, _ := readItem(map[string]any{"id": "minecraft:log", "Count": int64(1), "Damage": int64(1)}, 0)
	if it.ID != "minecraft:log" || it.Art != "minecraft:spruce_log" {
		t.Fatalf("%+v", it)
	}
	if it, _ := readItem(map[string]any{"id": "minecraft:wool", "Damage": int64(14)}, 0); it.Art != "minecraft:red_wool" {
		t.Fatalf("%+v", it)
	}
	// Newer versions have no top-level Damage, so their ids are left alone.
	if it, _ := readItem(map[string]any{"id": "minecraft:melon", "count": int64(1)}, 0); it.Art != "" {
		t.Fatalf("%+v", it)
	}
}
