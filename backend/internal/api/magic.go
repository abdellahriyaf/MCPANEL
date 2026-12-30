package api

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"

	"mcpanel/internal/mc"
)

// magicReq is the body of the owner's enchanting and effect controls.
type magicReq struct {
	Kind    string         `json:"kind"` // "enchant", "effect" or "potion"
	Slot    int            `json:"slot"`
	Ender   bool           `json:"ender"`
	Path    []int          `json:"path,omitempty"` // slot, then positions inside boxes and bundles
	ID      string         `json:"id"`
	Count   int            `json:"count"`
	Ench    map[string]int `json:"enchants"`
	Effect  string         `json:"effect"`
	Potion  string         `json:"potion"`
	Form    string         `json:"form,omitempty"`
	Key     string         `json:"key,omitempty"`
	Seconds int            `json:"seconds"`
	Level   int            `json:"level"`
	Name    string         `json:"name,omitempty"` // player name for the queue display only
}

// playerMagic serves the owner's enchant, effect and potion controls. It works
// while the player is online (the item is rewritten in place through RCON) or
// offline (the saved player file is edited after a backup, or effects wait in
// the login queue). The chosen enchantment or effect must be on this server's
// own list; nothing falls back to a vanilla list.
func (s *Server) playerMagic(w http.ResponseWriter, r *http.Request, c ctx) {
	if c.Role != "owner" {
		writeErr(w, 403, "only the owner can use this")
		return
	}
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req magicReq
	if !decode(w, r, &req) {
		return
	}
	uuid := r.PathValue("uuid")
	if !mc.ValidUUID(uuid) || (req.Kind != "enchant" && req.Kind != "effect" && req.Kind != "potion" && req.Kind != "item") {
		writeErr(w, 400, "invalid request")
		return
	}
	reg, err := s.loadRegistry(r.Context(), *i)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	version := reg.MCVersion
	if version == "" {
		if d, derr := s.detection(*i); derr == nil {
			version = d.MinecraftVersion
		}
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	// Held until the edit is done, so no start, backup or restore can overlap it.
	online, answered := mc.PlayerOnline(i.Dir, uuid)
	if !online && !answered && !stopped(s.statusOf(r, *i).State) {
		writeErr(w, 409, "cannot tell whether the player is online (RCON did not answer; is the server stopped?)")
		return
	}
	fail := func(err error) {
		s.Audit.Log(c.User, "player."+req.Kind, i.ID, "error", uuid)
		writeErr(w, 409, err.Error())
	}
	switch req.Kind {
	case "enchant":
		path := req.Path
		if len(path) == 0 {
			path = []int{req.Slot}
		}
		if len(path) != 1 || mc.SlotArg(path[0], req.Ender) == "" {
			fail(errors.New("invalid slot"))
			return
		}
		id, err := mc.CheckEnchantItem(reg, req.ID)
		if err != nil {
			fail(err)
			return
		}
		ench, err := mc.CheckEnchants(reg, version, req.Ench)
		if err != nil {
			fail(err)
			return
		}
		if err := mc.CheckEnchantCompat(reg, id, ench); err != nil {
			fail(err)
			return
		}
		// Only 1.12 and older store enchantments by number.
		var numeric map[string]int
		if mc.StoresNumericEnchants(version) {
			if numeric, err = mc.NumericEnchantIDs(reg, ench); err != nil {
				fail(err)
				return
			}
		}
		loc := mc.Loc{Ender: req.Ender, Path: path}
		if online {
			err = mc.EnchantOnline(i.Dir, uuid, version, loc, id, ench, numeric)
		} else {
			backups := filepath.Join(s.Cfg.DataDir, "playerdata-backups", i.ID)
			err = mc.EnchantFile(i.Dir, uuid, loc, id, ench, numeric, backups)
		}
		if err != nil {
			fail(err)
			return
		}
		s.Audit.Log(c.User, "player.enchant", i.ID, "ok", uuid)
		writeJSON(w, 200, map[string]any{"ok": true, "online": online, "enchants": ench})
	case "item":
		if !online && len(req.Path) != 1 {
			fail(errors.New("the player is offline: drag it onto a slot instead"))
			return
		}
		key := mc.NormalizeID(req.Key)
		if req.Form == "enchanted_book" {
			e := reg.Enchant(key)
			if e == nil || (e.MaxLevel > 0 && req.Level > e.MaxLevel) {
				fail(errors.New("this server does not have that enchantment level"))
				return
			}
		} else if reg.Potion(key) == nil {
			fail(errors.New("this server does not have that potion"))
			return
		}
		var err error
		loc := mc.Loc{Ender: req.Ender, Path: req.Path}
		switch {
		case len(req.Path) != 1:
			err = mc.GiveVariant(i.Dir, uuid, version, req.Form, key, req.Level, req.Count)
		case online:
			err = mc.GiveVariantSlot(i.Dir, uuid, version, loc, req.Form, key, req.Level, req.Count)
		default:
			numeric := -1
			if e := reg.Enchant(key); e != nil && e.NumericID != nil {
				numeric = *e.NumericID
			}
			backups := filepath.Join(s.Cfg.DataDir, "playerdata-backups", i.ID)
			err = mc.VariantFile(i.Dir, uuid, loc, req.Form, key, req.Level, req.Count, numeric, backups)
		}
		if err != nil {
			fail(err)
			return
		}
		s.Audit.Log(c.User, "player.item", i.ID, "ok", uuid)
		writeJSON(w, 200, map[string]any{"ok": true, "online": online})
	case "effect", "potion":
		// An empty effect name on kind "effect" removes all active effects (online only).
		if req.Kind == "effect" && strings.TrimSpace(req.Effect) == "" {
			if !online {
				fail(errors.New("removing effects only works while the player is online"))
				return
			}
			if err := mc.ClearEffects(i.Dir, uuid, version); err != nil {
				fail(err)
				return
			}
			s.Audit.Log(c.User, "player.effect.clear", i.ID, "ok", uuid)
			writeJSON(w, 200, map[string]any{"ok": true, "online": true, "cleared": true})
			return
		}
		list, err := pickEffects(reg, req.Kind, req.Effect, req.Potion, req.Seconds, req.Level)
		if err != nil {
			fail(err)
			return
		}
		if online {
			if err := mc.ApplyEffects(i.Dir, uuid, version, list); err != nil {
				fail(err)
				return
			}
			s.Audit.Log(c.User, "player."+req.Kind, i.ID, "ok", uuid)
			writeJSON(w, 200, map[string]any{"ok": true, "online": true})
			return
		}
		added, err := s.queueEffects(*i, uuid, req.Name, list, c.User)
		if err != nil {
			fail(err)
			return
		}
		s.Audit.Log(c.User, "player."+req.Kind, i.ID, "queued", uuid)
		writeJSON(w, 200, map[string]any{"ok": true, "online": false, "queued": added})
	}
}

// effectQueueList lists the effects waiting for a player's next login.
func (s *Server) effectQueueList(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	uuid := r.PathValue("uuid")
	if !mc.ValidUUID(uuid) {
		writeErr(w, 404, "invalid player id")
		return
	}
	entries, err := s.Store.QueuedEffects(i.ID, uuid)
	if err != nil {
		writeErr(w, 500, "could not read the effect queue")
		return
	}
	writeJSON(w, 200, map[string]any{"entries": entries})
}

// effectQueueAdd queues an effect or potion for an offline player only.
func (s *Server) effectQueueAdd(w http.ResponseWriter, r *http.Request, c ctx) {
	if c.Role != "owner" {
		writeErr(w, 403, "only the owner can use this")
		return
	}
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req magicReq
	if !decode(w, r, &req) {
		return
	}
	uuid := r.PathValue("uuid")
	if !mc.ValidUUID(uuid) || (req.Kind != "effect" && req.Kind != "potion") {
		writeErr(w, 400, "invalid request")
		return
	}
	reg, err := s.loadRegistry(r.Context(), *i)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	list, err := pickEffects(reg, req.Kind, req.Effect, req.Potion, req.Seconds, req.Level)
	if err != nil {
		writeErr(w, 422, err.Error())
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	online, answered := mc.PlayerOnline(i.Dir, uuid)
	if online {
		writeErr(w, 409, "the player is online now; use the effect control to give it right away")
		return
	}
	if !answered && !stopped(s.statusOf(r, *i).State) {
		writeErr(w, 409, "cannot tell whether the player is online (RCON did not answer; is the server stopped?)")
		return
	}
	added, err := s.queueEffects(*i, uuid, req.Name, list, c.User)
	if err != nil {
		s.Audit.Log(c.User, "player."+req.Kind, i.ID, "error", uuid)
		writeErr(w, 500, err.Error())
		return
	}
	s.Audit.Log(c.User, "player."+req.Kind+".queue", i.ID, "ok", uuid)
	writeJSON(w, 200, map[string]any{"ok": true, "queued": added})
}

// effectQueueDelete cancels one waiting effect.
func (s *Server) effectQueueDelete(w http.ResponseWriter, r *http.Request, c ctx) {
	if c.Role != "owner" {
		writeErr(w, 403, "only the owner can use this")
		return
	}
	i := s.inst(w, r)
	if i == nil {
		return
	}
	uuid, id := r.PathValue("uuid"), r.PathValue("eid")
	if !mc.ValidUUID(uuid) || !queueIDRe.MatchString(id) {
		writeErr(w, 400, "invalid request")
		return
	}
	ok, err := s.Store.DeleteQueuedEffect(i.ID, uuid, id)
	if err != nil {
		writeErr(w, 500, "could not cancel the queued effect")
		return
	}
	if !ok {
		writeErr(w, 404, "that queued effect is no longer there")
		return
	}
	s.Audit.Log(c.User, "player.effect.cancel", i.ID, "ok", uuid+" "+id)
	w.WriteHeader(204)
}
