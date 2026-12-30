package mc

import (
	"errors"
	"strings"

	"mcpanel/internal/mcversion"
)

const dataStoredFlat = 4325 // 1.21.5 dropped the "levels" wrapper

// VariantSlotCommand is VariantCommand aimed at one chosen slot.
func VariantSlotCommand(mcVersion, player, slot, form, key string, level, count int) (string, error) {
	give, err := VariantCommand(mcVersion, player, form, key, level, count)
	if err != nil {
		return "", err
	}
	rest := strings.SplitN(give, " ", 3)[2]
	v := mcversion.Parse(mcVersion)
	switch {
	case v.AtLeast(17, 0):
		return "item replace entity " + player + " " + slot + " with " + rest, nil
	case v.AtLeast(13, 0):
		return "replaceitem entity " + player + " " + slot + " " + rest, nil
	}
	return "replaceitem entity " + player + " slot." + slot + " " + rest, nil
}

// GiveVariantSlot puts one into a chosen slot of an online player.
func GiveVariantSlot(dir, uuid, mcVersion string, l Loc, form, key string, level, count int) error {
	slot := ""
	if len(l.Path) == 1 {
		slot = slotName(l.Path[0], l.Ender)
	}
	if slot == "" {
		return errors.New("choose a normal inventory slot")
	}
	return withPlayer(dir, uuid, func(player string, ask func(string) (string, error)) error {
		line, err := VariantSlotCommand(mcVersion, player, slot, form, key, level, count)
		if err != nil {
			return err
		}
		r, err := ask(line)
		if err == nil && !strings.HasPrefix(r, "Replaced") {
			err = errors.New("server refused: " + r)
		}
		return err
	})
}

// variantItem builds the saved form of a potion, tipped arrow or enchanted book.
func variantItem(dataVersion int, form, key string, level, count, numeric int) *tag {
	it := comp()
	it.set("id", strTag("minecraft:"+form))
	book := form == "enchanted_book"
	name := key
	if dataVersion < mcversion.DataComponents && key == "minecraft:sweeping_edge" {
		name = "minecraft:sweeping"
	}
	if dataVersion >= mcversion.DataComponents {
		it.set("count", intTag(count))
		c := it.ensure("components", 10)
		if !book {
			c.ensure("minecraft:potion_contents", 10).set("potion", strTag(name))
			return it
		}
		s := c.ensure("minecraft:stored_enchantments", 10)
		if dataVersion < dataStoredFlat {
			s = s.ensure("levels", 10)
		}
		s.set(name, intTag(level))
		return it
	}
	it.set("Count", byteTag(count))
	old := dataVersion < mcversion.DataFlattening
	if old {
		it.set("Damage", shortTag(0))
	}
	data := it.ensure("tag", 10)
	if !book {
		data.set("Potion", strTag(name))
		return it
	}
	e := comp()
	if old {
		e.set("id", shortTag(numeric))
	} else {
		e.set("id", strTag(name))
	}
	e.set("lvl", shortTag(level))
	data.set("StoredEnchantments", &tag{t: 9, elem: 10, list: []*tag{e}})
	return it
}

// VariantFile writes one into a slot of an offline player's save, after a backup.
// numeric is the 1.12 enchantment number, or -1 when the server list has none.
func VariantFile(dir, uuid string, l Loc, form, key string, level, count, numeric int, backupDir string) error {
	switch form {
	case "potion", "splash_potion", "lingering_potion", "tipped_arrow", "enchanted_book":
	default:
		return errors.New("unknown item form")
	}
	if !keyRe.MatchString(key) || count < 1 || count > 64 || level < 0 || level > 255 || len(l.Path) != 1 {
		return errors.New("invalid item or slot")
	}
	if !strings.Contains(key, ":") {
		key = "minecraft:" + key
	}
	return rewrite(dir, uuid, backupDir, func(root *tag) error {
		version := root.get("DataVersion").num()
		if form == "enchanted_book" && version < mcversion.DataFlattening && numeric < 0 {
			return errors.New("this server's enchantment list has no 1.12 numbers")
		}
		at, err := locate(root, l)
		if err != nil {
			return err
		}
		at.put(variantItem(version, form, key, level, count, numeric))
		return nil
	})
}
