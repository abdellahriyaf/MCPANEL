package api

import (
	"net/http"
	"strings"

	"mcpanel/internal/mc"
)

type itemHit struct {
	Name  string         `json:"name"`
	UUID  string         `json:"uuid"`
	Items map[string]int `json:"items"` // item id -> count carried, containers included
	Ender map[string]int `json:"enderChest"`
}

func countItems(list []mc.Item, want string, depth int, into map[string]int) {
	for _, it := range list {
		_, name, ok := strings.Cut(it.ID, ":")
		if !ok {
			name = it.ID
		}
		if strings.Contains(name, want) || it.ID == want {
			into[it.ID] += max(1, it.Count)
		}
		if depth < 4 {
			countItems(it.Items, want, depth+1, into)
		}
	}
}

// itemSearch looks through every known player's inventory and ender chest.
func (s *Server) itemSearch(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	want := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))), " ", "_")
	if len(want) < 2 || len(want) > 80 {
		writeErr(w, 400, "type at least two letters of an item name")
		return
	}
	d, err := s.detection(*i)
	if err != nil || !readableInventory(d.MinecraftVersion) {
		writeErr(w, 422, "read-only inventory is not supported for this Minecraft version")
		return
	}
	running := s.statusOf(r, *i).State == "active"
	players := mc.NamedList(i.Dir, "usercache.json")
	out, unread := []itemHit{}, 0
	for n, p := range players {
		if n >= 500 || r.Context().Err() != nil {
			break
		}
		if !mc.ValidUUID(p.UUID) {
			continue
		}
		var iv *mc.Inventory
		live := false
		if running && n < 30 {
			iv, live = mc.LiveInventory(i.Dir, p.UUID)
		}
		if !live {
			if iv, err = mc.ReadInventory(i.Dir, p.UUID); err != nil {
				unread++
				continue
			}
		}
		h := itemHit{Name: p.Name, UUID: p.UUID, Items: map[string]int{}, Ender: map[string]int{}}
		countItems(iv.Items, want, 0, h.Items)
		countItems(iv.EnderChest, want, 0, h.Ender)
		if len(h.Items)+len(h.Ender) > 0 {
			out = append(out, h)
		}
	}
	s.Audit.Log(c.User, "inventory.search", i.ID, "ok", want)
	writeJSON(w, 200, map[string]any{"players": out, "searched": len(players), "unread": unread})
}
