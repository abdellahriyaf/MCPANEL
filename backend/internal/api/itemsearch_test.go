package api

import (
	"testing"

	"mcpanel/internal/mc"
)

func TestCountItems(t *testing.T) {
	list := []mc.Item{{ID: "minecraft:diamond", Count: 3}, {ID: "minecraft:shulker_box", Count: 1, Items: []mc.Item{{ID: "minecraft:diamond", Count: 5}, {ID: "create:diamond_saw", Count: 1}}}}
	got := map[string]int{}
	countItems(list, "diamond", 0, got)
	if got["minecraft:diamond"] != 8 || got["create:diamond_saw"] != 1 || len(got) != 2 {
		t.Fatal(got)
	}
}
