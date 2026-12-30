package mc

import (
	"errors"
	"fmt"
	"strings"

	"mcpanel/internal/mcversion"
)

// VariantCommand builds "give" for a potion, tipped arrow or enchanted book.
func VariantCommand(mcVersion, player, form, key string, level, count int) (string, error) {
	switch form {
	case "potion", "splash_potion", "lingering_potion", "tipped_arrow", "enchanted_book":
	default:
		return "", errors.New("unknown item form")
	}
	if !keyRe.MatchString(key) || count < 1 || count > 64 || level < 0 || level > 255 {
		return "", errors.New("invalid item")
	}
	v := mcversion.Parse(mcVersion)
	if !v.Known {
		return "", mcversion.ErrUnknown
	}
	modern := v.AtLeast(20, 5)
	id := "minecraft:" + form
	book := form == "enchanted_book"
	if book {
		if level < 1 {
			return "", errors.New("invalid level")
		}
		name := strings.TrimPrefix(key, "minecraft:")
		if v.Before(13, 0) {
			// 1.12 stores book enchantments as numeric ids under StoredEnchantments,
			// using the old give form: give <player> <item> <count> <data> <tag>.
			if name == "sweeping_edge" || name == "sweeping" {
				name = "sweeping"
			}
			n, ok := oldEnchants[name]
			if !ok {
				return "", fmt.Errorf("this server's enchantment list has no 1.12 number for %s, so the book was not given", key)
			}
			return fmt.Sprintf("give %s %s %d 0 {StoredEnchantments:[{id:%ds,lvl:%ds}]}", player, id, count, n, level), nil
		}
		if !modern && name == "sweeping_edge" {
			key = "minecraft:sweeping"
		}
	}
	var data string
	switch {
	case !modern && book:
		data = fmt.Sprintf(`{StoredEnchantments:[{id:"%s",lvl:%d}]}`, key, level)
	case !modern:
		data = fmt.Sprintf(`{Potion:"%s"}`, key)
	case !book:
		data = fmt.Sprintf(`[potion_contents={potion:"%s"}]`, key)
	case v.AtLeast(21, 5):
		data = fmt.Sprintf(`[stored_enchantments={"%s":%d}]`, key, level)
	default:
		data = fmt.Sprintf(`[stored_enchantments={levels:{"%s":%d}}]`, key, level)
	}
	if v.Before(13, 0) {
		return fmt.Sprintf("give %s %s %d 0 %s", player, id, count, data), nil
	}
	return fmt.Sprintf("give %s %s%s %d", player, id, data, count), nil
}

// GiveVariant gives one to an online player.
func GiveVariant(dir, uuid, mcVersion, form, key string, level, count int) error {
	return withPlayer(dir, uuid, func(player string, ask func(string) (string, error)) error {
		line, err := VariantCommand(mcVersion, player, form, key, level, count)
		if err != nil {
			return err
		}
		r, err := ask(line)
		if err != nil {
			return err
		}
		if !commandOK(r) {
			return errors.New("server said: " + r)
		}
		return nil
	})
}
