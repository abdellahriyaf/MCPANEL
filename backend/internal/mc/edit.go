package mc

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var itemIDRe = regexp.MustCompile(`^([a-z0-9_.-]+:)?[a-z0-9_./-]+$`)

func slotName(slot int, ender bool) string {
	switch {
	case ender && slot >= 0 && slot < 27:
		return fmt.Sprintf("enderchest.%d", slot)
	case ender:
		return ""
	case slot >= 0 && slot < 9:
		return fmt.Sprintf("hotbar.%d", slot)
	case slot >= 9 && slot < 36:
		return fmt.Sprintf("inventory.%d", slot-9)
	case slot >= 100 && slot < 104:
		return [4]string{"armor.feet", "armor.legs", "armor.chest", "armor.head"}[slot-100]
	case slot == -106:
		return "weapon.offhand"
	}
	return ""
}

var (
	dataID    = regexp.MustCompile(`\bid: "([a-z0-9_.:/-]+)"`)
	dataCount = regexp.MustCompile(`\b[cC]ount: (\d+)`)
)

// OldCommand is the pre-1.17 way to set a slot: "replaceitem". 1.12 also puts
// "slot." in front of slot names.
type OldCommand int

const (
	ItemReplace     OldCommand = iota // 1.17 and newer
	ReplaceItem                       // 1.13 to 1.16
	ReplaceItemSlot                   // 1.12 and older
)

func setCommand(how OldCommand, player, slot, id string, count int) string {
	switch how {
	case ReplaceItem:
		return fmt.Sprintf("replaceitem entity %s %s %s %d", player, slot, id, count)
	case ReplaceItemSlot:
		return fmt.Sprintf("replaceitem entity %s slot.%s %s %d", player, slot, id, count)
	}
	return fmt.Sprintf("item replace entity %s %s with %s %d", player, slot, id, count)
}

// setSlotLine sets a slot to count items, or clears it when count is 0.
func setSlotLine(how OldCommand, player, slot, id string, count int) string {
	if count <= 0 {
		if how == ItemReplace {
			return fmt.Sprintf("item replace entity %s %s with minecraft:air", player, slot)
		}
		return setCommand(how, player, slot, "minecraft:air", 1)
	}
	return setCommand(how, player, slot, id, count)
}

// rawSlot is the server's whole reply about one slot.
func rawSlot(ask func(string) (string, error), player string, l Loc) (string, error) {
	where := "Inventory"
	if l.Ender {
		where = "EnderItems"
	}
	r, err := ask(fmt.Sprintf("data get entity %s %s[{Slot:%db}]", player, where, l.Path[0]))
	if err != nil {
		return "", err
	}
	// 1.21.5+ keeps armour and the off hand outside the Inventory list.
	if strings.HasPrefix(r, "Found no elements") && !l.Ender {
		for _, e := range equipmentSlots {
			if e.slot != l.Path[0] {
				continue
			}
			return ask(fmt.Sprintf("data get entity %s equipment.%s", player, e.key))
		}
	}
	return r, nil
}

// readLiveSlot asks the running server for one slot. plain is false when the item
// carries extra data (a name, enchantments or damage), which replaceitem cannot copy.
func readLiveSlot(ask func(string) (string, error), player string, l Loc) (id string, count int, plain bool, err error) {
	r, err := rawSlot(ask, player, l)
	if err != nil {
		return "", 0, false, err
	}
	if strings.HasPrefix(r, "Found no elements") {
		return "", 0, false, nil
	}
	i, k := dataID.FindStringSubmatch(r), dataCount.FindStringSubmatch(r)
	if !strings.Contains(r, "has the following entity data") || i == nil || k == nil {
		return "", 0, false, errors.New("could not read that slot")
	}
	count, _ = strconv.Atoi(k[1])
	return i[1], count, !strings.Contains(r, "components:") && !strings.Contains(r, "tag:"), nil
}

// maxCommand keeps a command inside what the server's RCON can read.
const maxCommand = 1400

// cutTag splits the "tag: {...}" part out of an item printed by the server, so
// that ids and counts inside the tag are not mistaken for the item's own.
func cutTag(s string) (rest, tag string, ok bool) {
	start := strings.Index(s, "tag: {")
	if start < 0 {
		return s, "", true
	}
	depth, quote := 0, byte(0)
	for i := start + 5; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '{':
			depth++
		case c == '}':
			if depth--; depth == 0 {
				return s[:start] + s[i+1:], s[start+5 : i+1], true
			}
		}
	}
	return s, "", false
}

// readOldSlot is readLiveSlot for 1.13 to 1.16: the returned item includes its
// tag, which replaceitem accepts. Items with mod data outside the tag are refused.
func readOldSlot(ask func(string) (string, error), player string, l Loc) (spec string, count int, err error) {
	where := "Inventory"
	if l.Ender {
		where = "EnderItems"
	}
	r, err := ask(fmt.Sprintf("data get entity %s %s[{Slot:%db}]", player, where, l.Path[0]))
	if err != nil || strings.HasPrefix(r, "Found no elements") {
		return "", 0, err
	}
	rest, tag, ok := cutTag(r)
	i, k := dataID.FindStringSubmatch(rest), dataCount.FindStringSubmatch(rest)
	if !ok || !strings.Contains(r, "has the following entity data") || i == nil || k == nil || !itemIDRe.MatchString(i[1]) {
		return "", 0, errors.New("could not read that slot")
	}
	if strings.Contains(rest, "ForgeCaps") || strings.ContainsAny(tag, "\r\n") {
		return "", 0, errors.New("this item has extra mod data; the player must disconnect to move it")
	}
	count, _ = strconv.Atoi(k[1])
	return i[1] + tag, count, nil
}

// placeOld puts an item in a slot and reads it back. The caller only empties or
// reduces the source after this succeeds.
func placeOld(ask func(string) (string, error), player string, l Loc, spec string, count int) error {
	line := setSlotLine(ReplaceItem, player, slotName(l.Path[0], l.Ender), spec, count)
	if len(line) > maxCommand {
		return errors.New("this item has too much data to move while online; the player must disconnect")
	}
	r, err := ask(line)
	if err != nil || !strings.HasPrefix(r, "Replaced") {
		return errors.New("server refused: " + r)
	}
	got, n, err := readOldSlot(ask, player, l)
	if err != nil || got != spec || n != count {
		return errors.New("the copy did not match, so the original was kept; check for an extra item")
	}
	return nil
}

// SetSlot replaces one slot of an online player with a vanilla command. count 0 empties it.
func SetSlot(dir, uuid string, slot int, ender bool, id string, count int, how OldCommand) error {
	name := slotName(slot, ender)
	if count == 0 {
		id, count = "minecraft:air", 1
	}
	if name == "" || len(id) > 100 || !itemIDRe.MatchString(id) || count < 1 || count > 99 {
		return errors.New("invalid slot, item or count")
	}
	c, ok := dial(dir)
	if !ok {
		return errors.New("editing needs the server running with RCON on")
	}
	defer c.Close()
	_, list, err := rconSend(c, 2, 2, "list uuids")
	if err != nil {
		return err
	}
	for _, m := range listRe.FindAllStringSubmatch(list, -1) {
		if m[2] != uuid {
			continue
		}
		_, r, err := rconSend(c, 3, 2, setCommand(how, m[1], name, id, count))
		if err != nil {
			return err
		}
		if !strings.HasPrefix(r, "Replaced") {
			return errors.New("server refused: " + r)
		}
		return nil
	}
	return errors.New("player must be online to edit")
}

// MoveSlot moves an online player's item into an empty slot. On 1.17 and newer
// the item is copied with all its data; older servers use replaceitem, which can
// only move plain items (no name, enchantment or damage). 1.12 cannot read a live
// inventory, so the player must disconnect there.
func MoveSlot(dir, uuid string, from, to Loc, how OldCommand) error {
	offline := errors.New("disconnect from the game to do that move")
	if len(from.Path) != 1 || len(to.Path) != 1 {
		return offline
	}
	a, b := slotName(from.Path[0], from.Ender), slotName(to.Path[0], to.Ender)
	if a == "" || b == "" {
		return errors.New("invalid slot")
	}
	c, ok := dial(dir)
	if !ok {
		return errors.New("editing needs the server running with RCON on")
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	n := int32(2)
	ask := func(command string) (string, error) {
		n++
		_, r, err := rconSend(c, n, 2, command)
		return r, err
	}
	list, err := ask("list uuids")
	if err != nil {
		return err
	}
	player := ""
	for _, m := range listRe.FindAllStringSubmatch(list, -1) {
		if m[2] == uuid {
			player = m[1]
		}
	}
	if player == "" {
		return offline
	}
	if how == ReplaceItemSlot {
		return move112(ask, func() (map[string]any, error) { return savedRoot(dir, uuid) }, player, from, to)
	}
	target, _, _, err := readLiveSlot(ask, player, to)
	if err != nil {
		return err
	}
	if target != "" {
		return errors.New("disconnect from the game to swap two items")
	}
	if how == ItemReplace {
		before, err := rawSlot(ask, player, from)
		if err != nil {
			return err
		}
		if strings.HasPrefix(before, "Found no elements") {
			return errors.New("that item is no longer there; refresh")
		}
		r, err := ask(fmt.Sprintf("item replace entity %s %s from entity %s %s", player, b, player, a))
		if err != nil {
			return errors.New("the server did not answer during the move; check the inventory for an extra copy")
		}
		if !strings.HasPrefix(r, "Replaced") {
			return errors.New("server refused the move: " + r)
		}
		// The player may have moved or used the item since it was copied.
		after, err := rawSlot(ask, player, from)
		if err != nil {
			return errors.New("could not check the first slot, so it was kept; check the inventory for an extra copy")
		}
		if after != before {
			wid, n := "", 0
			if m, k := dataID.FindStringSubmatch(before), dataCount.FindStringSubmatch(before); m != nil && k != nil {
				wid, n = m[1], atoi(k[1])
			}
			return removeCopy(ask, how, player, to, wid, n)
		}
		return clearSource(ask, how, player, from, a, b)
	}
	var id string
	var count int
	plain := true
	if how == ReplaceItem {
		id, count, err = readOldSlot(ask, player, from)
	} else {
		id, count, plain, err = readLiveSlot(ask, player, from)
	}
	if err != nil {
		return err
	}
	if id == "" || count < 1 {
		return errors.New("that item is no longer there; refresh")
	}
	if !plain {
		return errors.New("this item has extra data (name, enchantment or damage); the player must disconnect to move it")
	}
	if !plain {
		return offline
	}
	if err := placeOld(ask, player, to, id, count); err != nil {
		return err
	}
	var srcID string
	var srcCount int
	if how == ReplaceItem {
		srcID, srcCount, err = readOldSlot(ask, player, from)
	} else {
		srcID, srcCount, _, err = readLiveSlot(ask, player, from)
	}
	if err != nil {
		return errors.New("could not check the first slot, so it was kept; check the inventory for an extra copy")
	}
	if srcID != id || srcCount != count {
		return removeCopy(ask, how, player, to, id, count)
	}
	return clearSource(ask, how, player, from, a, b)
}

// SpreadLive splits part of an online player's stack onto other slots. 1.17 and
// newer use "item replace ... from"/"with"; 1.13 to 1.16 use "replaceitem". Both
// make a plain item, so stacks carrying extra data (names, enchantments, damage)
// are refused instead of losing it. 1.12 cannot read a live inventory.
func SpreadLive(dir, uuid string, from Loc, to []Loc, each int, how OldCommand) error {
	if len(from.Path) != 1 || len(to) == 0 || len(to) > 40 || each < 1 || each > 64 {
		return errors.New("disconnect from the game to do that inside boxes and bundles")
	}
	c, ok := dial(dir)
	if !ok {
		return errors.New("editing needs the server running with RCON on")
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(15 * time.Second))
	n := int32(2)
	ask := func(command string) (string, error) {
		n++
		_, r, err := rconSend(c, n, 2, command)
		return r, err
	}
	list, err := ask("list uuids")
	if err != nil {
		return err
	}
	player := ""
	for _, m := range listRe.FindAllStringSubmatch(list, -1) {
		if m[2] == uuid {
			player = m[1]
		}
	}
	if player == "" {
		return errors.New("the player left the game; try again")
	}
	if how == ReplaceItemSlot {
		return split112(ask, func() (map[string]any, error) { return savedRoot(dir, uuid) }, player, from, to, int64(each))
	}
	// read returns the id and count in a slot; an empty slot has id "".
	read := func(l Loc) (string, int, error) {
		if how == ReplaceItem {
			return readOldSlot(ask, player, l)
		}
		id, k, plain, err := readLiveSlot(ask, player, l)
		if err == nil && id != "" && !plain {
			err = errors.New("this item has extra data (name, enchantment or damage); the player must disconnect to split it")
		}
		return id, k, err
	}
	a := slotName(from.Path[0], from.Ender)
	id, have, err := read(from)
	if err != nil {
		return err
	}
	if a == "" || id == "" || have < each*len(to) {
		return errors.New("there are not enough items in that slot; refresh and try again")
	}
	type target struct {
		name  string
		total int
		loc   Loc
		had   int
	}
	targets, seen := []target{}, map[string]bool{a: true}
	for _, l := range to {
		if len(l.Path) != 1 {
			return errors.New("disconnect from the game to do that inside boxes and bundles")
		}
		name := slotName(l.Path[0], l.Ender)
		if name == "" || seen[name] {
			return errors.New("invalid slot")
		}
		seen[name] = true
		other, k, err := read(l)
		if err != nil {
			return err
		}
		if other != "" && (other != id || k+each > 64) {
			return errors.New("choose empty slots, or stacks of the same item with room")
		}
		targets = append(targets, target{name, k + each, l, k})
	}
	set := func(name string, count int) error {
		r, err := ask(setSlotLine(how, player, name, id, count))
		if err == nil && !strings.HasPrefix(r, "Replaced") {
			err = errors.New("server refused: " + r)
		}
		return err
	}
	put := func(t target, count int) error {
		if how == ReplaceItem && count > 0 {
			return placeOld(ask, player, t.loc, id, count)
		}
		return set(t.name, count)
	}
	// undo puts the targets back, only while the first stack is confirmed untouched
	undo := func(done int) bool {
		if _, now, err := read(from); err != nil || now != have {
			return false
		}
		for _, t := range targets[:done] {
			if put(t, t.had) != nil {
				return false
			}
		}
		return true
	}
	for done, t := range targets {
		var err error
		if how == ReplaceItem {
			err = placeOld(ask, player, t.loc, id, t.total)
		} else {
			err = set(t.name, t.total)
		}
		if err != nil {
			if done > 0 && !undo(done) {
				return fmt.Errorf("stopped after %d slots; check the inventory for extra items: %w", done, err)
			}
			return err
		}
	}
	// The player may have moved or used the first stack while the others were filled.
	now, k, err := read(from)
	if err != nil {
		return errors.New("items were placed but the first stack could not be checked, so it was not reduced; check for extra items")
	}
	if now != id || k != have {
		for _, t := range targets {
			// only a slot that still holds exactly what was put there is changed back
			if got, n, err := read(t.loc); err != nil || got != id || n != t.total || put(t, t.had) != nil {
				return errors.New("the player changed that stack during the split; check the inventory for extra items")
			}
		}
		return errors.New("the player changed that stack during the split; nothing was split")
	}
	if left := have - each*len(targets); how == ReplaceItem && len(setSlotLine(how, player, a, id, left)) > maxCommand {
		return errors.New("items were placed but the first stack was not reduced: too much item data")
	} else if err := set(a, left); err != nil {
		if undo(len(targets)) {
			return fmt.Errorf("nothing was split: %w", err)
		}
		return fmt.Errorf("items were placed but the first stack was not reduced: %w", err)
	}
	return nil
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

// removeCopy takes back a copy after the first slot changed under a move. The
// slot is emptied only if it still holds what was copied, so that an item the
// player put there is never destroyed.
func removeCopy(ask func(string) (string, error), how OldCommand, player string, to Loc, id string, count int) error {
	var got string
	var n int
	var err error
	if how == ReplaceItem {
		got, n, err = readOldSlot(ask, player, to)
	} else {
		got, n, _, err = readLiveSlot(ask, player, to)
	}
	if err == nil && got == id && n == count {
		r, err := ask(setSlotLine(how, player, slotName(to.Path[0], to.Ender), "", 0))
		if err == nil && strings.HasPrefix(r, "Replaced") {
			return errors.New("the player changed that slot during the move; nothing was moved")
		}
	}
	return errors.New("the player changed that slot during the move; check the inventory for an extra copy")
}

// clearSource empties the slot an item was copied from. If that fails, the copy
// is removed again, but only when the original is confirmed to be still there:
// an unsure case may leave two copies, never none.
func clearSource(ask func(string) (string, error), how OldCommand, player string, from Loc, a, b string) error {
	r, err := ask(setSlotLine(how, player, a, "", 0))
	if err == nil && strings.HasPrefix(r, "Replaced") {
		return nil
	}
	var id string
	var readErr error
	if how == ReplaceItem {
		id, _, readErr = readOldSlot(ask, player, from)
	} else {
		id, _, _, readErr = readLiveSlot(ask, player, from)
	}
	if readErr == nil && id == "" {
		return nil // it was emptied after all
	}
	if readErr == nil {
		if r, err := ask(setSlotLine(how, player, b, "", 0)); err == nil && strings.HasPrefix(r, "Replaced") {
			return errors.New("the move did not work, so nothing was moved; try again")
		}
	}
	return errors.New("the move could not be finished; check the inventory for an extra copy")
}
