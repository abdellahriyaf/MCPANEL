package mc

import (
	"errors"
	"strings"
	"testing"
)

func TestFailedClearNeverLeavesTwoOrNone(t *testing.T) {
	for name, stillThere := range map[string]bool{"original kept": true, "already gone": false} {
		var removedCopy bool
		ask := func(c string) (string, error) {
			switch {
			case strings.HasPrefix(c, "data get") && stillThere:
				return `P has the following entity data: {id: "minecraft:stone", count: 3, Slot: 1b}`, nil
			case strings.HasPrefix(c, "data get"):
				return "Found no elements matching Inventory", nil
			case strings.Contains(c, "container.2"):
				removedCopy = true
				return "Replaced", nil
			}
			return "", errors.New("lost reply")
		}
		err := clearSource(ask, ItemReplace, "P", Loc{Path: []int{10}}, "container.1", "container.2")
		if removedCopy != stillThere || (err != nil) != stillThere {
			t.Errorf("%s: removed=%v err=%v", name, removedCopy, err)
		}
	}
}

func TestVariantSlotCommand(t *testing.T) {
	for v, want := range map[string]string{
		"1.12.2": "replaceitem entity P slot.container.5 minecraft:enchanted_book 1 0 {StoredEnchantments",
		"1.16.5": "replaceitem entity P container.5 minecraft:enchanted_book{StoredEnchantments",
		"1.20.1": "item replace entity P container.5 with minecraft:enchanted_book{StoredEnchantments",
		"1.21.5": "item replace entity P container.5 with minecraft:enchanted_book[stored_enchantments",
	} {
		key := "minecraft:sharpness"
		got, err := VariantSlotCommand(v, "P", "container.5", "enchanted_book", key, 1, 1)
		if err != nil || !strings.HasPrefix(got, want) {
			t.Errorf("%s: %q %v", v, got, err)
		}
	}
}

func TestSavedBookForms(t *testing.T) {
	for version, want := range map[int]string{
		1343: `{StoredEnchantments:[{id:16s,lvl:2s}]}`,
		3465: `{StoredEnchantments:[{id:"minecraft:sharpness",lvl:2s}]}`,
	} {
		got, ok := tagText(variantItem(version, "enchanted_book", "minecraft:sharpness", 2, 1, 16).get("tag"))
		if !ok || got != want {
			t.Errorf("%d: %s", version, got)
		}
	}
	for version, want := range map[int]string{3955: `{levels:{`, 4325: `"`} {
		c := variantItem(version, "enchanted_book", "minecraft:sharpness", 2, 1, -1).get("components").get("minecraft:stored_enchantments")
		if (c.get("levels") != nil) != (want == `{levels:{`) {
			t.Errorf("%d: wrong wrapper", version)
		}
	}
}
