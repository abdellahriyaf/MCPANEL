package mc

import "testing"

func TestCutTag(t *testing.T) {
	rest, tag, ok := cutTag(`X has the following entity data: {Slot: 0b, id: "minecraft:bow", tag: {display: {Name: '{"text":"a}"}'}, Enchantments: [{id: "minecraft:power", lvl: 1s}]}, Count: 1b}`)
	if !ok || tag != `{display: {Name: '{"text":"a}"}'}, Enchantments: [{id: "minecraft:power", lvl: 1s}]}` {
		t.Fatal(tag)
	}
	if m := dataID.FindStringSubmatch(rest); m == nil || m[1] != "minecraft:bow" {
		t.Fatal(rest)
	}
	if _, _, ok := cutTag(`tag: {a: 1`); ok {
		t.Fatal("cut-off tag accepted")
	}
}
