package mc

// Command builders for owner tools. They only format already-validated names:
// whether an enchantment, effect or potion exists is checked against the
// server's own registry (see registry.go / enchant.go), never a fixed list.

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"mcpanel/internal/mcversion"
)

var keyRe = regexp.MustCompile(`^[a-z0-9_.-]+:[a-z0-9_/.-]+$`)

// EnchantCommand builds a command that puts a plain enchanted item in a slot.
// The panel now prefers EnchantOnline / EnchantFile, which keep existing item
// data; this formatter remains for callers that build a fresh item.
func EnchantCommand(mcVersion, player, slot, id string, count int, ench map[string]int) (string, error) {
	if !itemIDRe.MatchString(id) || count < 1 || count > 99 || len(ench) < 1 || len(ench) > maxEnchantmentsPerItem {
		return "", errors.New("invalid item or enchantments")
	}
	v := mcversion.Parse(mcVersion)
	if !v.Known {
		return "", mcversion.ErrUnknown
	}
	modern := v.AtLeast(20, 5)
	keys := make([]string, 0, len(ench))
	for k, l := range ench {
		if !keyRe.MatchString(k) || l < 1 || l > 255 {
			return "", errors.New("invalid enchantment or level")
		}
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var parts []string
	for _, orig := range keys {
		name := strings.TrimPrefix(orig, "minecraft:")
		// Before 1.20.5 Sweeping Edge was called "sweeping".
		if name == "sweeping_edge" || name == "sweeping" {
			if modern {
				name = "sweeping_edge"
			} else {
				name = "sweeping"
			}
		}
		k := "minecraft:" + name
		if modern {
			parts = append(parts, fmt.Sprintf(`"%s":%d`, k, ench[orig]))
		} else {
			parts = append(parts, fmt.Sprintf(`{id:"%s",lvl:%ds}`, k, ench[orig]))
		}
	}
	all := strings.Join(parts, ",")
	switch {
	case v.Before(13, 0):
		return "", errors.New("1.12 needs numeric enchantment ids from the server's registry")
	case v.AtLeast(21, 5):
		return fmt.Sprintf("item replace entity %s %s with %s[minecraft:enchantments={%s}] %d", player, slot, id, all, count), nil
	case modern:
		return fmt.Sprintf("item replace entity %s %s with %s[minecraft:enchantments={levels:{%s}}] %d", player, slot, id, all, count), nil
	case v.AtLeast(17, 0):
		return fmt.Sprintf("item replace entity %s %s with %s{Enchantments:[%s]} %d", player, slot, id, all, count), nil
	default:
		return fmt.Sprintf("replaceitem entity %s %s %s{Enchantments:[%s]} %d", player, slot, id, all, count), nil
	}
}

// EffectCommand gives an effect, or removes all of them when effect is empty.
func EffectCommand(mcVersion, player, effect string, seconds, level int) (string, error) {
	v := mcversion.Parse(mcVersion)
	if !v.Known {
		return "", mcversion.ErrUnknown
	}
	if effect == "" {
		if v.Before(13, 0) {
			return "effect " + player + " clear", nil
		}
		return "effect clear " + player, nil
	}
	if !keyRe.MatchString(effect) || seconds < 1 || seconds > 1_000_000 || level < 1 || level > 256 {
		return "", errors.New("invalid effect, time or level")
	}
	verb := "effect give "
	if v.Before(13, 0) {
		verb = "effect "
	}
	return fmt.Sprintf("%s%s %s %d %d", verb, player, effect, seconds, level-1), nil
}

// CheckEnchantSlot checks that a slot still holds the same plain stack. It is
// kept for callers that only need a read-only check; enchanting itself keeps
// the item's data instead of rebuilding the item.
func CheckEnchantSlot(dir, uuid, player string, ask func(string) (string, error), l Loc, how OldCommand, id string, count int) error {
	if len(l.Path) != 1 || slotName(l.Path[0], l.Ender) == "" || !itemIDRe.MatchString(id) || count < 1 || count > 99 {
		return errors.New("invalid slot, item or count")
	}
	var got string
	var n int
	plain := true
	var err error
	if how == ReplaceItemSlot {
		if _, err = ask("save-all flush"); err != nil {
			return err
		}
		var root map[string]any
		if root, err = savedRoot(dir, uuid); err != nil {
			return err
		}
		var it savedItem
		if it, err = savedSlot(root, l); err != nil {
			return err
		}
		got, n = it.id, int(it.count)
	} else {
		got, n, plain, err = readLiveSlot(ask, player, l)
		if err != nil {
			return err
		}
	}
	if got == "" {
		return errors.New("that slot is empty now; refresh the inventory and try again")
	}
	if got != id || n != count {
		return errors.New("the slot changed since the inventory was shown; refresh and try again")
	}
	if !plain {
		return errors.New("this item has extra data (name, enchantments, wear or mod data), and enchanting would erase it; only plain items can be enchanted here")
	}
	return nil
}

// SlotArg names a player slot the way the given version's command expects.
func SlotArg(slot int, ender bool) string { return slotName(slot, ender) }
