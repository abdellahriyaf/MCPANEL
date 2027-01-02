package mc

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// CollectLive is the game's double click for an online player: plain stacks of the
// same item are gathered onto one slot. 1.17 and newer use "item replace", 1.13 to
// 1.16 use "replaceitem". Both make plain items, so stacks with extra data (names,
// enchantments, damage) are never touched. 1.12 cannot read a live inventory.
func CollectLive(dir, uuid string, at Loc, how OldCommand) error {
	if len(at.Path) != 1 || slotName(at.Path[0], at.Ender) == "" {
		return errors.New("disconnect from the game to do that inside boxes and bundles")
	}
	if how == ReplaceItemSlot {
		return errors.New("on Minecraft 1.12 the player must disconnect to collect items")
	}
	iv, ok := LiveInventory(dir, uuid)
	if !ok {
		return errors.New("could not read the player's items")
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
	items := iv.Items
	if at.Ender {
		items = iv.EnderChest
	}
	// read returns the id and count in a slot; plain is false when it has extra data.
	read := func(slot int) (id string, count int, plain bool, err error) {
		return readLiveSlot(ask, player, Loc{Ender: at.Ender, Path: []int{slot}})
	}
	set := func(slot, count int, id string) error {
		r, err := ask(setSlotLine(how, player, slotName(slot, at.Ender), id, count))
		if err == nil && !strings.HasPrefix(r, "Replaced") {
			err = errors.New("server refused: " + r)
		}
		return err
	}
	to := at.Path[0]
	id, have, plain, err := read(to)
	if err != nil {
		return err
	}
	if id == "" || !itemIDRe.MatchString(id) {
		return errors.New("that item is no longer there; refresh")
	}
	if !plain {
		return errors.New("this item has extra data (name, enchantment or damage); the player must disconnect to collect it")
	}
	probe := comp()
	probe.set("id", strTag(id))
	limit := maxStack(probe)
	type stack struct{ slot, count int }
	var from []stack
	for _, it := range items {
		if it.Slot == to || slotName(it.Slot, at.Ender) == "" || have >= limit {
			continue
		}
		other, count, plain, err := read(it.Slot)
		if err != nil {
			return err
		}
		if other == id && plain {
			from = append(from, stack{it.Slot, count})
		}
	}
	// part stacks first, full stacks last, as in the game
	slices.SortStableFunc(from, func(a, b stack) int {
		return min(a.count/limit, 1) - min(b.count/limit, 1)
	})
	for _, s := range from {
		give := min(limit-have, s.count)
		if give <= 0 {
			break
		}
		// the player may have changed either stack since it was read
		if _, now, _, err := read(s.slot); err != nil || now != s.count {
			return errors.New("the player changed the items while collecting; refresh and try again")
		}
		if now, k, plain, err := read(to); err != nil || now != id || k != have || !plain {
			return errors.New("the player changed the items while collecting; refresh and try again")
		}
		// fill the target first: a failure then leaves extra items instead of losing them
		if err := set(to, have+give, id); err != nil {
			return err
		}
		if other, now, _, err := read(s.slot); err != nil || other != id || now != s.count {
			if got, k, _, e := read(to); e == nil && got == id && k == have+give && set(to, have, id) == nil {
				return errors.New("the player changed the items while collecting; refresh and try again")
			}
			return errors.New("the player changed the items while collecting; check the inventory for extra items")
		}
		if err := set(s.slot, s.count-give, id); err != nil {
			if _, now, _, e := read(s.slot); e == nil && now == s.count && set(to, have, id) == nil {
				return fmt.Errorf("nothing more was collected: %w", err)
			}
			return fmt.Errorf("stopped half way, check the inventory: %w", err)
		}
		have += give
	}
	return nil
}
