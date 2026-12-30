package mc

import (
	"strings"
	"testing"
)

func TestWornItemsAndOldTags(t *testing.T) {
	got := withWorn(nil, parseSNBT(`{head: {id: "minecraft:iron_helmet", count: 1}}`))
	if len(got) != 1 || got[0].Slot != 103 {
		t.Fatalf("worn: %+v", got)
	}
	ask := func(cmd string) (string, error) {
		if strings.HasSuffix(cmd, "equipment.head") {
			return `Steve has the following entity data: {id: "minecraft:iron_helmet", count: 1}`, nil
		}
		return "Found no elements matching Inventory", nil
	}
	if id, n, _, err := readLiveSlot(ask, "Steve", Loc{Path: []int{103}}); err != nil || id != "minecraft:iron_helmet" || n != 1 {
		t.Fatal(id, n, err)
	}
	it, ok := readItem(map[string]any{"id": int64(276), "tag": map[string]any{"ench": []any{map[string]any{"id": int64(16), "lvl": int64(5)}}}}, 0)
	if !ok || it.Tags != "sharpness 5" {
		t.Fatalf("%+v", it)
	}
}
