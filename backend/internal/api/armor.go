package api

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"mcpanel/internal/mc"
)

const anyArmorKey = "any_armor"

// anyArmor reports whether the owner lets every item go into armour slots.
func (s *Server) anyArmor() bool {
	b, found, err := s.Store.GetSetting(anyArmorKey)
	return err == nil && found && string(b) == "true"
}

func (s *Server) armorRule(w http.ResponseWriter, r *http.Request, c ctx) {
	if r.Method == http.MethodPut {
		var req struct {
			Any bool `json:"any"`
		}
		if c.Role != "owner" {
			writeErr(w, 403, "only the owner can change this")
			return
		}
		if !decode(w, r, &req) {
			return
		}
		if err := s.Store.PutSetting(anyArmorKey, req.Any); err != nil {
			writeErr(w, 500, "could not save the setting")
			return
		}
		s.Audit.Log(c.User, "inventory.any-armor", "", "ok", map[bool]string{true: "on", false: "off"}[req.Any])
	}
	writeJSON(w, 200, map[string]any{"any": s.anyArmor(), "canChange": c.Role == "owner"})
}

// fits reports whether an item may sit in a slot. Only armour slots (100-103) are limited.
func fits(slot int, id string) bool {
	_, n, ok := strings.Cut(id, ":")
	if !ok {
		n = id
	}
	ends := func(s string) bool { return strings.HasSuffix(n, s) }
	switch slot {
	case 103:
		return ends("_helmet") || ends("_head") || ends("_skull") || n == "skull" || n == "carved_pumpkin"
	case 102:
		return ends("_chestplate") || n == "elytra"
	case 101:
		return ends("_leggings")
	case 100:
		return ends("_boots")
	}
	return true
}

func armorSlot(l mc.Loc) bool {
	return !l.Ender && len(l.Path) == 1 && l.Path[0] >= 100 && l.Path[0] <= 103
}

// itemID finds the item at a location, following boxes and bundles.
func itemID(iv *mc.Inventory, l mc.Loc) string {
	list := iv.Items
	if l.Ender {
		list = iv.EnderChest
	}
	id := ""
	for _, slot := range l.Path {
		i := slices.IndexFunc(list, func(x mc.Item) bool { return x.Slot == slot })
		if i < 0 {
			return ""
		}
		id, list = list[i].ID, list[i].Items
	}
	return id
}

var errArmor = errors.New("that item does not belong in that armor slot (the owner can allow it on the Inventory page)")

// checkArmorMove refuses a move, split or swap that puts a wrong item on a player.
func checkArmorMove(iv *mc.Inventory, from mc.Loc, to []mc.Loc) error {
	item := itemID(iv, from)
	for _, t := range to {
		if armorSlot(t) && item != "" && !fits(t.Path[0], item) {
			return errArmor
		}
	}
	// a swap sends the target's item back to the source
	if len(to) == 1 && armorSlot(from) {
		if other := itemID(iv, to[0]); other != "" && !fits(from.Path[0], other) {
			return errArmor
		}
	}
	return nil
}
