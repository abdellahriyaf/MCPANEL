package mc

// 1.12 cannot report a live inventory, so the server is asked to save and the
// player file is read instead.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

func savedRoot(dir, uuid string) (map[string]any, error) {
	if !UUIDRe.MatchString(uuid) {
		return nil, errors.New("invalid player id")
	}
	level := "world"
	if p, err := ReadProperties(dir); err == nil && p["level-name"] != "" {
		level = p["level-name"]
	}
	f, _, err := openRegular(dir, playerRel(dir, level, uuid), os.O_RDONLY)
	if err != nil {
		return nil, errors.New("could not read this player's save file")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 8<<20))
	if err != nil {
		return nil, err
	}
	root, err := ParseNBT(bytes.NewReader(raw))
	if err == nil {
		addItemTags(root, raw)
	}
	return root, err
}

type savedItem struct {
	id            string
	count, damage int64
	tag           string // the item's extra data as command text
}

// savedSlot returns the plain item in a slot; the zero value means empty.
func savedSlot(root map[string]any, l Loc) (savedItem, error) {
	key := "Inventory"
	if l.Ender {
		key = "EnderItems"
	}
	list, ok := root[key].([]any)
	if !ok {
		return savedItem{}, errors.New("could not read the saved inventory")
	}
	for _, x := range list {
		m := obj(x)
		if s, ok := m["Slot"].(int64); !ok || s != int64(l.Path[0]) {
			continue
		}
		text, _ := m[itemTextKey].(string)
		if m["ForgeCaps"] != nil || m["tag"] != nil && text == "" {
			return savedItem{}, errors.New("this item has extra data (name, enchantment, wear or mod data); the player must disconnect to move it")
		}
		id, _ := m["id"].(string)
		count, _ := m["Count"].(int64)
		damage, _ := m["Damage"].(int64)
		if !itemIDRe.MatchString(id) || count < 1 || damage < 0 {
			return savedItem{}, errors.New("could not read that slot")
		}
		return savedItem{id, count, damage, text}, nil
	}
	return savedItem{}, nil
}

// move112 copies an item to an empty slot, checks the copy in a fresh save and
// only then empties the source.
func move112(ask func(string) (string, error), read func() (map[string]any, error), player string, from, to Loc) error {
	a, b := slotName(from.Path[0], from.Ender), slotName(to.Path[0], to.Ender)
	look := func() (src, dst savedItem, err error) {
		if _, err = ask("save-all flush"); err != nil {
			return
		}
		root, err := read()
		if err != nil {
			return
		}
		if src, err = savedSlot(root, from); err != nil {
			return
		}
		dst, err = savedSlot(root, to)
		return
	}
	replace := func(slot, id string, count, damage int64, data string) error {
		line := strings.TrimSpace(fmt.Sprintf("replaceitem entity %s slot.%s %s %d %d %s", player, slot, id, count, damage, data))
		if len(line) > maxCommand {
			return errors.New("this item has too much data to move while the player is online")
		}
		r, err := ask(line)
		if err != nil || !strings.HasPrefix(r, "Replaced") {
			return errors.New("server refused: " + r)
		}
		return nil
	}
	src, dst, err := look()
	if err != nil {
		return err
	}
	if src.id == "" {
		return errors.New("that item is no longer there; refresh")
	}
	if dst.id != "" {
		return errors.New("disconnect from the game to swap two items")
	}
	if err := replace(b, src.id, src.count, src.damage, src.tag); err != nil {
		return err
	}
	now, copied, err := look()
	if err != nil || copied != src {
		return errors.New("could not confirm the copy, so the original was kept; check for an extra item")
	}
	if now != src {
		if err := replace(b, "minecraft:air", 1, 0, ""); err != nil {
			return err
		}
		return errors.New("the player changed that slot during the move; nothing was moved")
	}
	if err := replace(a, "minecraft:air", 1, 0, ""); err != nil {
		if now, _, e := look(); e == nil && now == src && replace(b, "minecraft:air", 1, 0, "") == nil {
			return fmt.Errorf("nothing was moved: %w", err)
		}
		return fmt.Errorf("check the inventory for an extra copy: %w", err)
	}
	return nil
}

// split112 puts "each" items on every target, checks them in a fresh save and
// only then reduces the source.
func split112(ask func(string) (string, error), read func() (map[string]any, error), player string, from Loc, to []Loc, each int64) error {
	all := append([]Loc{from}, to...)
	seen := map[string]bool{}
	for _, l := range all {
		if len(l.Path) != 1 {
			return errors.New("disconnect from the game to do that inside boxes and bundles")
		}
		name := slotName(l.Path[0], l.Ender)
		if name == "" || seen[name] {
			return errors.New("invalid slot")
		}
		seen[name] = true
	}
	look := func() ([]savedItem, error) {
		if _, err := ask("save-all flush"); err != nil {
			return nil, err
		}
		root, err := read()
		if err != nil {
			return nil, err
		}
		out := make([]savedItem, len(all))
		for i, l := range all {
			if out[i], err = savedSlot(root, l); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	set := func(l Loc, it savedItem) error {
		if it.id == "" {
			it = savedItem{id: "minecraft:air", count: 1}
		}
		line := strings.TrimSpace(fmt.Sprintf("replaceitem entity %s slot.%s %s %d %d %s", player, slotName(l.Path[0], l.Ender), it.id, it.count, it.damage, it.tag))
		if len(line) > maxCommand {
			return errors.New("this item has too much data to split while the player is online")
		}
		r, err := ask(line)
		if err != nil || !strings.HasPrefix(r, "Replaced") {
			return errors.New("server refused: " + r)
		}
		return nil
	}
	old, err := look()
	if err != nil {
		return err
	}
	src := old[0]
	if src.id == "" || src.count < each*int64(len(to)) {
		return errors.New("there are not enough items in that slot; refresh and try again")
	}
	want := []savedItem{src}
	for _, t := range old[1:] {
		if t.id != "" && (t.id != src.id || t.damage != src.damage || t.tag != src.tag || t.count+each > 64) {
			return errors.New("choose empty slots, or stacks of the same item with room")
		}
		want = append(want, savedItem{src.id, t.count + each, src.damage, src.tag})
	}
	for i, l := range to {
		if err := set(l, want[i+1]); err != nil {
			return fmt.Errorf("stopped early; check for extra items: %w", err)
		}
	}
	now, err := look()
	if err != nil {
		return errors.New("could not confirm the split, so the first stack was not reduced; check for extra items")
	}
	for i := range to {
		if now[i+1] != want[i+1] {
			return errors.New("could not confirm the split, so the first stack was not reduced; check for extra items")
		}
	}
	if now[0] != src {
		for i, l := range to {
			if err := set(l, old[i+1]); err != nil {
				return err
			}
		}
		return errors.New("the player changed that slot during the split; nothing was split")
	}
	left := savedItem{}
	if n := src.count - each*int64(len(to)); n > 0 {
		left = savedItem{src.id, n, src.damage, src.tag}
	}
	return set(from, left)
}
