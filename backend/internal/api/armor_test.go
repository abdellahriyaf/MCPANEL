package api

import (
	"testing"

	"mcpanel/internal/mc"
)

func TestArmorRule(t *testing.T) {
	if fits(101, "minecraft:glowstone") || !fits(103, "minecraft:carved_pumpkin") || !fits(100, "mod:ruby_boots") || !fits(-106, "minecraft:obsidian") {
		t.Fatal("wrong fit")
	}
	at := func(s int) mc.Loc { return mc.Loc{Path: []int{s}} }
	iv := &mc.Inventory{Items: []mc.Item{{Slot: 0, ID: "minecraft:obsidian"}, {Slot: 100, ID: "minecraft:iron_boots"}}}
	if checkArmorMove(iv, at(0), []mc.Loc{at(100)}) == nil || checkArmorMove(iv, at(100), []mc.Loc{at(0)}) == nil {
		t.Fatal("block allowed into armour")
	}
	if checkArmorMove(iv, at(100), []mc.Loc{at(5)}) != nil {
		t.Fatal("taking armour off refused")
	}
}
