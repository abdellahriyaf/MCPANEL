package mc

import (
	"slices"
	"strings"
	"testing"
)

func TestMagicCommands(t *testing.T) {
	e := map[string]int{"minecraft:sharpness": 5}
	for v, want := range map[string]string{
		"1.16.5": `replaceitem entity A hotbar.0 minecraft:stick{Enchantments:[{id:"minecraft:sharpness",lvl:5s}]} 1`,
		"1.20.1": `item replace entity A hotbar.0 with minecraft:stick{Enchantments:[{id:"minecraft:sharpness",lvl:5s}]} 1`,
		"1.21.1": `item replace entity A hotbar.0 with minecraft:stick[minecraft:enchantments={levels:{"minecraft:sharpness":5}}] 1`,
		"26.1":   `item replace entity A hotbar.0 with minecraft:stick[minecraft:enchantments={"minecraft:sharpness":5}] 1`,
	} {
		got, err := EnchantCommand(v, "A", "hotbar.0", "minecraft:stick", 1, e)
		if err != nil || got != want {
			t.Error(v, got, err)
		}
	}
	// 1.12 stores enchantments by number; the formatter refuses without numeric ids.
	if _, err := EnchantCommand("1.12.2", "A", "hotbar.0", "minecraft:stick", 1, e); err == nil {
		t.Error("1.12 enchantment without numeric id accepted")
	}
	if got, _ := EffectCommand("1.20.1", "A", "minecraft:speed", 30, 2); got != "effect give A minecraft:speed 30 1" {
		t.Error(got)
	}
	// Sweeping Edge was called "sweeping" before 1.20.5.
	sweep := map[string]int{"minecraft:sweeping_edge": 3}
	for v, want := range map[string]string{
		"1.16.5": `replaceitem entity A hotbar.0 minecraft:diamond_sword{Enchantments:[{id:"minecraft:sweeping",lvl:3s}]} 1`,
		"1.20.1": `item replace entity A hotbar.0 with minecraft:diamond_sword{Enchantments:[{id:"minecraft:sweeping",lvl:3s}]} 1`,
		"1.20.5": `item replace entity A hotbar.0 with minecraft:diamond_sword[minecraft:enchantments={levels:{"minecraft:sweeping_edge":3}}] 1`,
		"1.21.1": `item replace entity A hotbar.0 with minecraft:diamond_sword[minecraft:enchantments={levels:{"minecraft:sweeping_edge":3}}] 1`,
	} {
		got, err := EnchantCommand(v, "A", "hotbar.0", "minecraft:diamond_sword", 1, sweep)
		if err != nil || got != want {
			t.Errorf("sweeping %s: %q %v", v, got, err)
		}
	}
	// Nothing typed can add a second command.
	if _, err := EffectCommand("1.20.1", "A", "minecraft:speed\nop A", 30, 2); err == nil {
		t.Error("injected command accepted")
	}
	if _, err := EnchantCommand("1.20.1", "A", "hotbar.0", "minecraft:stick", 1, map[string]int{"minecraft:sharpness; op A": 1}); err == nil {
		t.Error("injected enchantment accepted")
	}
}

func TestEnchantSlotCheck(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	good := `Alex has the following entity data: {Slot: 0b, id: "minecraft:diamond_sword", Count: 1b}`
	for _, tc := range []struct {
		name, slot string
		refuse     bool
	}{
		{"correct slot", good, false},
		{"slot changed", `Alex has the following entity data: {Slot: 0b, id: "minecraft:dirt", Count: 1b}`, true},
		{"count changed", `Alex has the following entity data: {Slot: 0b, id: "minecraft:diamond_sword", Count: 2b}`, true},
		{"slot empty", "Found no elements matching Inventory", true},
		{"item with data", `Alex has the following entity data: {Slot: 0b, id: "minecraft:diamond_sword", Count: 1b, components: {"minecraft:custom_name": '"x"'}}`, true},
	} {
		reply := func(cmd string) string {
			switch {
			case cmd == "list uuids":
				return "There are 1 of a max of 20 players online: Alex (" + id + ")"
			case strings.HasPrefix(cmd, "data get"):
				return tc.slot
			}
			return "Replaced a slot"
		}
		dir, sent := fakeRCON(t, reply)
		err := ForPlayer(dir, id, func(player string, ask func(string) (string, error)) (string, error) {
			if err := CheckEnchantSlot(dir, id, player, ask, Loc{Path: []int{0}}, ItemReplace, "minecraft:diamond_sword", 1); err != nil {
				return "", err
			}
			return EnchantCommand("1.21.1", player, "hotbar.0", "minecraft:diamond_sword", 1, map[string]int{"minecraft:sharpness": 5})
		})
		wrote := slices.ContainsFunc(*sent, func(c string) bool { return strings.HasPrefix(c, "item replace") })
		if tc.refuse && (err == nil || wrote) {
			t.Errorf("%s: allowed, err=%v sent=%v", tc.name, err, *sent)
		}
		if !tc.refuse && (err != nil || !wrote) {
			t.Errorf("%s: refused, err=%v sent=%v", tc.name, err, *sent)
		}
	}
}
