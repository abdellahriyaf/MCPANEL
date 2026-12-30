package api

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"mcpanel/internal/mc"
	"mcpanel/internal/store"
)

const (
	regTestUUID      = "123e4567-e89b-12d3-a456-426614174000"
	regTestOtherUUID = "123e4567-e89b-12d3-a456-426614174001"
	regTestMagicBase = "/api/instances/s1/players/" + regTestUUID
)

// resetRegCache clears the package-wide registry cache so one test's server
// (all test servers are called "s1") never answers for another's.
func resetRegCache(t *testing.T) {
	t.Helper()
	clear := func() {
		regMu.Lock()
		regCache = map[string]regCacheEntry{}
		regMu.Unlock()
	}
	clear()
	t.Cleanup(clear)
}

func regTestPNG(t *testing.T, size int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, size, size))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func regTestZip(t *testing.T, mcVersion, loader string, reg map[string]any, icons map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	add := func(name string, body []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	m, err := json.Marshal(map[string]any{"format": 1, "kind": "mcpanel-item-export", "mcVersion": mcVersion, "loader": loader, "dataVersion": 3955, "exportedAt": "2026-12-27T10:00:00Z", "exporter": "api-test"})
	if err != nil {
		t.Fatal(err)
	}
	add("manifest.json", m)
	rj, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	add("registry.json", rj)
	for key, png := range icons {
		add("icons/"+key+".png", png)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func apiTestRegistry() map[string]any {
	return map[string]any{
		"items": []any{
			map[string]any{"id": "minecraft:diamond_sword", "name": "Diamond Sword", "stack": 1},
			map[string]any{"id": "minecraft:diamond_boots", "name": "Diamond Boots", "stack": 1},
			map[string]any{"id": "minecraft:enchanted_book", "name": "Enchanted Book", "stack": 1},
			map[string]any{"id": "mymod:rune_sword", "name": "Rune Sword", "stack": 1},
		},
		"tabs": []any{
			map[string]any{"id": "minecraft:combat", "name": "Combat", "icon": "minecraft:diamond_sword", "items": []any{"minecraft:diamond_sword", "minecraft:diamond_boots"}},
		},
		"enchantments": []any{
			map[string]any{"id": "minecraft:sharpness", "name": "Sharpness", "maxLevel": 5, "supported": []any{"minecraft:diamond_sword"}, "primary": []any{"minecraft:diamond_sword"}, "exclusive": []any{"minecraft:smite"}, "weight": 10},
			map[string]any{"id": "minecraft:smite", "name": "Smite", "maxLevel": 5, "supported": []any{"minecraft:diamond_sword"}, "exclusive": []any{"minecraft:sharpness"}, "weight": 5},
			map[string]any{"id": "minecraft:feather_falling", "name": "Feather Falling", "maxLevel": 4, "supported": []any{"minecraft:diamond_boots"}},
			map[string]any{"id": "mymod:frost", "name": "Frost", "maxLevel": 3, "supported": []any{"mymod:rune_sword"}},
		},
		"effects": []any{
			map[string]any{"id": "minecraft:speed", "name": "Speed", "category": "beneficial"},
			map[string]any{"id": "minecraft:night_vision", "name": "Night Vision", "category": "beneficial"},
			map[string]any{"id": "mymod:chill", "name": "Chill", "category": "neutral"},
		},
		"potions": []any{
			map[string]any{"id": "minecraft:swiftness", "name": "Potion of Swiftness", "effects": []any{map[string]any{"effect": "minecraft:speed", "seconds": 180, "level": 1}}},
			map[string]any{"id": "mymod:iced_tea", "name": "Iced Tea", "effects": []any{map[string]any{"effect": "mymod:chill", "seconds": 30, "level": 2}}},
		},
		"notes": []any{"test export"},
	}
}

func decodeBody(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("bad JSON answer %q: %v", w.Body.String(), err)
	}
}

func uploadExportRaw(t *testing.T, e *env, field, filename string, data []byte, c *http.Cookie, csrf string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if field != "" {
		fw, err := mw.CreateFormFile(field, filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/instances/s1/registry/export", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if c != nil {
		r.AddCookie(c)
	}
	if csrf != "" {
		r.Header.Set("X-CSRF-Token", csrf)
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func regTestUpload(t *testing.T, e *env, c *http.Cookie, csrf, version string, reg map[string]any) {
	t.Helper()
	z := regTestZip(t, version, "fabric", reg, map[string][]byte{"minecraft.diamond_sword": regTestPNG(t, 16)})
	w := uploadExportRaw(t, e, "file", "export.zip", z, c, csrf)
	if w.Code != 200 {
		t.Fatalf("upload export: %d %s", w.Code, w.Body)
	}
}

// regTestPlayerFile writes a minimal saved player with one item in slot 0.
func regTestPlayerFile(t *testing.T, dir, uuid string, dv int, itemID string) {
	t.Helper()
	var n bytes.Buffer
	name := func(s string) {
		binary.Write(&n, binary.BigEndian, uint16(len(s)))
		n.WriteString(s)
	}
	named := func(tag byte, s string) {
		n.WriteByte(tag)
		name(s)
	}
	i32 := func(s string, v int32) {
		named(3, s)
		binary.Write(&n, binary.BigEndian, v)
	}
	n.Write([]byte{10, 0, 0}) // root compound, empty name
	i32("DataVersion", int32(dv))
	i32("XpLevel", 7)
	named(9, "Inventory")
	n.WriteByte(10)
	binary.Write(&n, binary.BigEndian, int32(1))
	named(1, "Slot")
	n.WriteByte(0)
	named(8, "id")
	name(itemID)
	if dv >= 3837 {
		i32("count", 1)
		named(10, "components")
		n.WriteByte(0)
	} else {
		named(1, "Count")
		n.WriteByte(1)
	}
	n.WriteByte(0) // end item
	n.WriteByte(0) // end root
	var z bytes.Buffer
	zw := gzip.NewWriter(&z)
	if _, err := zw.Write(n.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	pdir := filepath.Join(dir, "world", "playerdata")
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pdir, uuid+".dat"), z.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

type regInvItem struct {
	Slot     int            `json:"slot"`
	ID       string         `json:"id"`
	Count    int            `json:"count"`
	Enchants map[string]int `json:"enchants"`
}

func regTestInventory(t *testing.T, e *env, c *http.Cookie, uuid string) []regInvItem {
	t.Helper()
	w := e.do("GET", "/api/instances/s1/players/"+uuid+"/inventory", nil, c, "")
	if w.Code != 200 {
		t.Fatalf("inventory %d %s", w.Code, w.Body)
	}
	var out struct {
		Items []regInvItem `json:"items"`
	}
	decodeBody(t, w, &out)
	return out.Items
}

func regTestQueue(t *testing.T, e *env, c *http.Cookie, uuid string) []store.QueuedEffect {
	t.Helper()
	w := e.do("GET", "/api/instances/s1/players/"+uuid+"/effect-queue", nil, c, "")
	if w.Code != 200 {
		t.Fatalf("effect queue list %d %s", w.Code, w.Body)
	}
	var out struct {
		Entries []store.QueuedEffect `json:"entries"`
	}
	decodeBody(t, w, &out)
	return out.Entries
}

// rconRec is a fake RCON server that records every command it receives.
type rconRec struct {
	mu   sync.Mutex
	cmds []string
}

func (r *rconRec) add(c string) {
	r.mu.Lock()
	r.cmds = append(r.cmds, c)
	r.mu.Unlock()
}

func (r *rconRec) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.cmds)
}

func (r *rconRec) has(want string) bool { return slices.Contains(r.list(), want) }

// regTestStartRcon runs a fake RCON server for dir and records the commands.
// online maps player names to uuids; slots maps a full "data get ..." command
// to the item text the server should print.
func regTestStartRcon(t *testing.T, dir string, online map[string]string, slots map[string]string) *rconRec {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	rec := &rconRec{}
	reply := func(cmd string) string {
		switch {
		case cmd == "list" || cmd == "list uuids":
			if len(online) == 0 {
				return "There are 0 of a max of 20 players online:"
			}
			var who []string
			for name, uuid := range online {
				who = append(who, name+" ("+uuid+")")
			}
			slices.Sort(who)
			return "There are " + strconv.Itoa(len(who)) + " of a max of 20 players online: " + strings.Join(who, ", ")
		case strings.HasPrefix(cmd, "data get "):
			if v, ok := slots[cmd]; ok {
				return "Alex has the following entity data: " + v
			}
			return "Found no elements matching Inventory"
		case strings.HasPrefix(cmd, "item replace"), strings.HasPrefix(cmd, "replaceitem"), strings.HasPrefix(cmd, "effect "):
			return "Applied " + cmd
		}
		return "Unknown command"
	}
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				for {
					var n int32
					if binary.Read(c, binary.LittleEndian, &n) != nil || n < 10 || n > 1<<16 {
						return
					}
					b := make([]byte, n)
					if _, err := io.ReadFull(c, b); err != nil {
						return
					}
					out := ""
					if binary.LittleEndian.Uint32(b[4:]) == 2 {
						cmd := string(b[8 : n-2])
						rec.add(cmd)
						out = reply(cmd)
					}
					r := make([]byte, 14+len(out))
					binary.LittleEndian.PutUint32(r, uint32(10+len(out)))
					copy(r[4:8], b[:4])
					copy(r[12:], out)
					if _, err := c.Write(r); err != nil {
						return
					}
				}
			}(conn)
		}
	}()
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	props := "enable-rcon=true\nrcon.password=x\nrcon.port=" + port + "\nlevel-name=world\n"
	if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte(props), 0o600); err != nil {
		t.Fatal(err)
	}
	return rec
}

func TestRegistryExportLifecycle(t *testing.T) {
	e := setup(t)
	resetRegCache(t)
	c, csrf := e.login(t, "owner")
	vc, vcs := e.login(t, "viewer")

	// Without an export or game files the built-in list for the version is used.
	w := e.do("GET", "/api/instances/s1/registry", nil, vc, "")
	if w.Code != 200 {
		t.Fatalf("registry get %d %s", w.Code, w.Body)
	}
	var reg mc.Registry
	decodeBody(t, w, &reg)
	if reg.Source != "gamefiles" || len(reg.Items) == 0 || len(reg.Tabs) != 0 || len(reg.Enchantments) == 0 || len(reg.Effects) == 0 || len(reg.Potions) == 0 {
		t.Fatalf("built-in data is missing: %+v", reg)
	}
	if notes := strings.Join(reg.Notes, " "); !strings.Contains(notes, "built-in vanilla list") {
		t.Fatalf("missing note: %s", notes)
	}

	swordPNG := regTestPNG(t, 16)
	zipA := regTestZip(t, "1.21.1", "fabric", apiTestRegistry(), map[string][]byte{"minecraft.diamond_sword": swordPNG})

	// Only the owner may upload, and only with the CSRF token.
	if w := uploadExportRaw(t, e, "file", "export.zip", zipA, vc, vcs); w.Code != 403 {
		t.Fatalf("viewer upload %d %s", w.Code, w.Body)
	}
	if w := uploadExportRaw(t, e, "file", "export.zip", zipA, c, ""); w.Code != 403 {
		t.Fatalf("upload without CSRF %d", w.Code)
	}
	if w := uploadExportRaw(t, e, "file", "export.zip", zipA, nil, ""); w.Code != 401 {
		t.Fatalf("anonymous upload %d", w.Code)
	}
	if w := e.do("POST", "/api/instances/s1/registry/export", map[string]any{"zip": "x"}, c, csrf); w.Code != 415 {
		t.Fatalf("JSON upload %d %s", w.Code, w.Body)
	}
	if w := uploadExportRaw(t, e, "file", "", nil, c, csrf); w.Code != 400 {
		t.Fatalf("empty multipart upload %d %s", w.Code, w.Body)
	}
	if w := uploadExportRaw(t, e, "file", "export.zip", nil, c, csrf); w.Code != 400 {
		t.Fatalf("zero byte upload %d %s", w.Code, w.Body)
	}

	w = uploadExportRaw(t, e, "file", "export.zip", zipA, c, csrf)
	if w.Code != 200 {
		t.Fatalf("upload %d %s", w.Code, w.Body)
	}
	var sum map[string]any
	decodeBody(t, w, &sum)
	if sum["ok"] != true || sum["source"] != "export" || sum["mcVersion"] != "1.21.1" || sum["loader"] != "fabric" ||
		sum["items"] != float64(4) || sum["tabs"] != float64(1) || sum["enchantments"] != float64(4) ||
		sum["effects"] != float64(3) || sum["potions"] != float64(2) || sum["missingIcons"] != float64(3) {
		t.Fatalf("upload summary: %v", sum)
	}
	printA, _ := sum["print"].(string)
	if len(printA) != 12 {
		t.Fatalf("print %q", printA)
	}

	// The full registry is readable by viewers and is the uploaded export.
	w = e.do("GET", "/api/instances/s1/registry", nil, vc, "")
	decodeBody(t, w, &reg)
	if reg.Source != "export" || reg.Print != printA || reg.MCVersion != "1.21.1" || len(reg.Items) != 4 || len(reg.Tabs) != 1 || len(reg.Enchantments) != 4 || len(reg.Effects) != 3 || len(reg.Potions) != 2 {
		t.Fatalf("registry after upload: %+v", reg)
	}
	if reg.Items[0].Icon != "minecraft.diamond_sword" || reg.Items[1].Icon != "" || !slices.Equal(reg.MissingIcons, []string{"minecraft:diamond_boots", "minecraft:enchanted_book", "mymod:rune_sword"}) {
		t.Fatalf("icons: %+v missing %v", reg.Items, reg.MissingIcons)
	}
	if len(reg.Tabs[0].Items) != 2 || reg.Tabs[0].Icon != "minecraft:diamond_sword" {
		t.Fatalf("tab: %+v", reg.Tabs[0])
	}

	// The uploaded picture is served byte for byte; nothing else is.
	w = e.do("GET", "/api/instances/s1/registry/icon/minecraft.diamond_sword", nil, vc, "")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || !bytes.Equal(w.Body.Bytes(), swordPNG) {
		t.Fatalf("icon: %d %q len=%d", w.Code, w.Header().Get("Content-Type"), w.Body.Len())
	}
	for _, key := range []string{"minecraft.diamond_boots", "nope", "..%2Fregistry", "..%2F..%2Fserver.properties", "minecraft.diamond_sword.png"} {
		if w := e.do("GET", "/api/instances/s1/registry/icon/"+key, nil, vc, ""); w.Code != 404 {
			t.Fatalf("icon %q: %d %s", key, w.Code, w.Body)
		}
	}

	// An export for another Minecraft version is refused and the current one stays.
	w = uploadExportRaw(t, e, "file", "export.zip", regTestZip(t, "1.20.1", "fabric", apiTestRegistry(), nil), c, csrf)
	if w.Code != 422 || !strings.Contains(w.Body.String(), "made for Minecraft 1.20.1") {
		t.Fatalf("wrong version: %d %s", w.Code, w.Body)
	}
	w = uploadExportRaw(t, e, "file", "evil.zip", []byte("this is not a zip"), c, csrf)
	if w.Code != 422 || !strings.Contains(w.Body.String(), "not a zip") {
		t.Fatalf("bad zip: %d %s", w.Code, w.Body)
	}
	w = uploadExportRaw(t, e, "zip", "export.zip", zipA, c, csrf)
	if w.Code != 400 {
		t.Fatalf("wrong field: %d %s", w.Code, w.Body)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.s.Cfg.DataDir, "registries")); len(entries) != 1 || entries[0].Name() != "s1" {
		t.Fatalf("temporary upload files were left behind: %v", entries)
	}
	w = e.do("GET", "/api/instances/s1/registry", nil, c, "")
	decodeBody(t, w, &reg)
	if reg.Print != printA || len(reg.Potions) != 2 {
		t.Fatalf("a refused upload replaced the export: %+v", reg)
	}

	// A good second export replaces the first completely.
	reg2 := apiTestRegistry()
	reg2["potions"] = []any{}
	zipB := regTestZip(t, "1.21.1", "fabric", reg2, map[string][]byte{"minecraft.diamond_sword": swordPNG})
	w = uploadExportRaw(t, e, "file", "export.zip", zipB, c, csrf)
	if w.Code != 200 {
		t.Fatalf("second upload %d %s", w.Code, w.Body)
	}
	w = e.do("GET", "/api/instances/s1/registry", nil, c, "")
	decodeBody(t, w, &reg)
	if reg.Print == printA || len(reg.Potions) != 0 || len(reg.Items) != 4 {
		t.Fatalf("second export not active: %+v", reg)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.s.Cfg.DataDir, "registries")); len(entries) != 1 || entries[0].Name() != "s1" {
		t.Fatalf("old export folder left behind: %v", entries)
	}

	// Removing needs the owner; then the panel falls back to the game files again.
	if w := e.do("DELETE", "/api/instances/s1/registry/export", nil, vc, vcs); w.Code != 403 {
		t.Fatalf("viewer delete %d", w.Code)
	}
	if w := e.do("DELETE", "/api/instances/s1/registry/export", nil, c, ""); w.Code != 403 {
		t.Fatalf("delete without CSRF %d", w.Code)
	}
	if w := e.do("DELETE", "/api/instances/s1/registry/export", nil, c, csrf); w.Code != 204 {
		t.Fatalf("delete %d %s", w.Code, w.Body)
	}
	reg = mc.Registry{}
	w = e.do("GET", "/api/instances/s1/registry", nil, c, "")
	decodeBody(t, w, &reg)
	if reg.Source != "gamefiles" || reg.Items[0].Icon != "" {
		t.Fatalf("after delete: %+v", reg)
	}
	if w := e.do("GET", "/api/instances/s1/registry/icon/minecraft.diamond_sword", nil, c, ""); w.Code != 404 {
		t.Fatalf("icon after delete %d", w.Code)
	}
}

func TestMagicOfflineEnchantAndEffects(t *testing.T) {
	e := setup(t)
	resetRegCache(t)
	c, csrf := e.login(t, "owner")
	vc, vcs := e.login(t, "viewer")
	regTestUpload(t, e, c, csrf, "1.21.1", apiTestRegistry())
	regTestPlayerFile(t, e.dir, regTestUUID, 2586, "minecraft:diamond_sword")
	backups := filepath.Join(e.s.Cfg.DataDir, "playerdata-backups", "s1")
	magic := func(body map[string]any) *httptest.ResponseRecorder {
		return e.do("POST", regTestMagicBase+"/magic", body, c, csrf)
	}

	if w := e.do("POST", regTestMagicBase+"/magic", map[string]any{"kind": "enchant", "slot": 0, "id": "minecraft:diamond_sword", "enchants": map[string]any{"minecraft:sharpness": 1}}, vc, vcs); w.Code != 403 {
		t.Fatalf("viewer magic %d %s", w.Code, w.Body)
	}
	bad := []struct {
		name string
		body map[string]any
		want string
	}{
		{"unknown enchantment", map[string]any{"kind": "enchant", "slot": 0, "id": "minecraft:diamond_sword", "enchants": map[string]any{"minecraft:looting": 3}}, "does not have the enchantment"},
		{"above max level", map[string]any{"kind": "enchant", "slot": 0, "id": "minecraft:diamond_sword", "enchants": map[string]any{"minecraft:sharpness": 6}}, "level 1 to 5"},
		{"not for this item", map[string]any{"kind": "enchant", "slot": 0, "id": "minecraft:diamond_sword", "enchants": map[string]any{"minecraft:feather_falling": 1}}, "cannot be put on"},
		{"exclusive pair", map[string]any{"kind": "enchant", "slot": 0, "id": "minecraft:diamond_sword", "enchants": map[string]any{"minecraft:sharpness": 5, "minecraft:smite": 2}}, "cannot be on the same item"},
		{"unknown item", map[string]any{"kind": "enchant", "slot": 0, "id": "minecraft:stick", "enchants": map[string]any{"minecraft:sharpness": 1}}, "does not have the item"},
		{"slot holds something else", map[string]any{"kind": "enchant", "slot": 0, "id": "minecraft:diamond_boots", "enchants": map[string]any{"minecraft:feather_falling": 4}}, "slot changed"},
		{"bad slot", map[string]any{"kind": "enchant", "slot": 999, "id": "minecraft:diamond_sword", "enchants": map[string]any{"minecraft:sharpness": 1}}, "invalid slot"},
		{"nested path", map[string]any{"kind": "enchant", "slot": 0, "path": []int{0, 1}, "id": "minecraft:diamond_sword", "enchants": map[string]any{"minecraft:sharpness": 1}}, "invalid slot"},
		{"no enchantments chosen", map[string]any{"kind": "enchant", "slot": 0, "id": "minecraft:diamond_sword", "enchants": map[string]any{}}, "choose 1 to 40"},
		{"unknown effect", map[string]any{"kind": "effect", "effect": "minecraft:haste", "seconds": 30, "level": 1}, "does not have the effect"},
		{"unknown potion", map[string]any{"kind": "potion", "potion": "minecraft:healing"}, "does not have the potion"},
		{"effect time", map[string]any{"kind": "effect", "effect": "minecraft:speed", "seconds": 0, "level": 1}, "effect time must be"},
		{"effect level", map[string]any{"kind": "effect", "effect": "minecraft:speed", "seconds": 30, "level": 0}, "effect level must be"},
		{"clear while offline", map[string]any{"kind": "effect", "effect": "", "seconds": 0, "level": 0}, "only works while the player is online"},
	}
	for _, tc := range bad {
		w := magic(tc.body)
		if w.Code != 409 || !strings.Contains(w.Body.String(), tc.want) {
			t.Fatalf("%s: %d %s", tc.name, w.Code, w.Body)
		}
	}
	if q := regTestQueue(t, e, c, regTestUUID); len(q) != 0 {
		t.Fatalf("refused requests queued effects: %+v", q)
	}
	if baks, _ := os.ReadDir(backups); len(baks) != 0 {
		t.Fatalf("refused requests made backups: %v", baks)
	}
	if items := regTestInventory(t, e, c, regTestUUID); len(items) != 1 || len(items[0].Enchants) != 0 {
		t.Fatalf("refused request changed the item: %+v", items)
	}

	// Offline enchanting edits the saved item in place (after a backup).
	w := magic(map[string]any{"kind": "enchant", "slot": 0, "ender": false, "path": []int{0}, "id": "minecraft:diamond_sword", "count": 1, "enchants": map[string]any{"sharpness": 4}})
	if w.Code != 200 {
		t.Fatalf("enchant offline: %d %s", w.Code, w.Body)
	}
	var ans struct {
		OK       bool           `json:"ok"`
		Online   bool           `json:"online"`
		Cleared  bool           `json:"cleared"`
		Enchants map[string]int `json:"enchants"`
		Queued   []store.QueuedEffect
	}
	decodeBody(t, w, &ans)
	if !ans.OK || ans.Online || ans.Enchants["minecraft:sharpness"] != 4 {
		t.Fatalf("enchant answer: %+v", ans)
	}
	items := regTestInventory(t, e, c, regTestUUID)
	if len(items) != 1 || items[0].ID != "minecraft:diamond_sword" || items[0].Count != 1 || len(items[0].Enchants) != 1 || items[0].Enchants["minecraft:sharpness"] != 4 {
		t.Fatalf("item after enchant: %+v", items)
	}
	if baks, err := os.ReadDir(backups); err != nil || len(baks) != 1 {
		t.Fatalf("backup after offline enchant: %v %v", baks, err)
	}
	// The backup is the file from before the edit (no enchantments).
	w = e.do("GET", "/api/instances/s1/registry", nil, c, "")
	if w.Code != 200 {
		t.Fatal("registry unreadable")
	}

	// Choosing only smite replaces the enchantment list.
	w = magic(map[string]any{"kind": "enchant", "slot": 0, "path": []int{0}, "id": "minecraft:diamond_sword", "enchants": map[string]any{"minecraft:smite": 2}})
	if w.Code != 200 {
		t.Fatalf("second enchant: %d %s", w.Code, w.Body)
	}
	items = regTestInventory(t, e, c, regTestUUID)
	if len(items) != 1 || len(items[0].Enchants) != 1 || items[0].Enchants["minecraft:smite"] != 2 {
		t.Fatalf("item after second enchant: %+v", items)
	}

	// Enchanting a book takes any enchantment from the list.
	regTestPlayerFile(t, e.dir, regTestOtherUUID, 2586, "minecraft:enchanted_book")
	book := "/api/instances/s1/players/" + regTestOtherUUID + "/magic"
	w = e.do("POST", book, map[string]any{"kind": "enchant", "slot": 0, "id": "minecraft:enchanted_book", "enchants": map[string]any{"minecraft:sharpness": 5, "mymod:frost": 3}}, c, csrf)
	if w.Code != 200 {
		t.Fatalf("book enchant: %d %s", w.Code, w.Body)
	}
	bookItems := regTestInventory(t, e, c, regTestOtherUUID)
	if len(bookItems) != 1 || bookItems[0].Enchants["minecraft:sharpness"] != 5 || bookItems[0].Enchants["mymod:frost"] != 3 {
		t.Fatalf("book after enchant: %+v", bookItems)
	}

	// Offline effects and potions wait in the login queue (one row per effect).
	for _, tc := range []struct {
		body     map[string]any
		effect   string
		secs, lv int
	}{
		{map[string]any{"kind": "effect", "effect": "minecraft:speed", "seconds": 60, "level": 2, "name": "Alex"}, "minecraft:speed", 60, 2},
		{map[string]any{"kind": "effect", "effect": "mymod:chill", "seconds": 45, "level": 3, "name": "Alex"}, "mymod:chill", 45, 3},
		{map[string]any{"kind": "potion", "potion": "mymod:iced_tea", "name": "Alex"}, "mymod:chill", 30, 2},
		{map[string]any{"kind": "potion", "potion": "minecraft:swiftness"}, "minecraft:speed", 180, 1},
	} {
		w := magic(tc.body)
		if w.Code != 200 {
			t.Fatalf("%v: %d %s", tc.body, w.Code, w.Body)
		}
		ans = struct {
			OK       bool           `json:"ok"`
			Online   bool           `json:"online"`
			Cleared  bool           `json:"cleared"`
			Enchants map[string]int `json:"enchants"`
			Queued   []store.QueuedEffect
		}{}
		decodeBody(t, w, &ans)
		if !ans.OK || ans.Online || len(ans.Queued) != 1 || ans.Queued[0].Effect != tc.effect || ans.Queued[0].Seconds != tc.secs || ans.Queued[0].Level != tc.lv {
			t.Fatalf("%v: answer %+v", tc.body, ans)
		}
		if len(ans.Queued[0].ID) != 24 || ans.Queued[0].UUID != regTestUUID || ans.Queued[0].CreatedBy != "owner" || ans.Queued[0].Error != "" || ans.Queued[0].CreatedAt.IsZero() {
			t.Fatalf("queued entry: %+v", ans.Queued[0])
		}
		if strings.Contains(w.Body.String(), `"serverId"`) {
			t.Fatalf("queue answer leaks the server id: %s", w.Body)
		}
	}
	q := regTestQueue(t, e, c, regTestUUID)
	if len(q) != 4 {
		t.Fatalf("queue: %+v", q)
	}
	wantFx := []struct {
		effect   string
		secs, lv int
	}{{"minecraft:speed", 60, 2}, {"mymod:chill", 45, 3}, {"mymod:chill", 30, 2}, {"minecraft:speed", 180, 1}}
	for i, wf := range wantFx {
		if q[i].Effect != wf.effect || q[i].Seconds != wf.secs || q[i].Level != wf.lv {
			t.Fatalf("queue[%d] = %+v, want %+v", i, q[i], wf)
		}
	}
	if q[0].Name != "Alex" || q[3].Name != "" {
		t.Fatalf("names: %q %q", q[0].Name, q[3].Name)
	}
	// Viewers can see the queue too.
	if w := e.do("GET", regTestMagicBase+"/effect-queue", nil, vc, ""); w.Code != 200 {
		t.Fatalf("viewer queue list %d", w.Code)
	}
	if w := e.do("GET", "/api/instances/s1/players/not-a-uuid/effect-queue", nil, c, ""); w.Code != 404 {
		t.Fatalf("bad uuid queue list %d", w.Code)
	}
}

func TestMagicWorksWithoutExportAndKeepsVanillaLevels(t *testing.T) {
	e := setup(t)
	resetRegCache(t)
	c, csrf := e.login(t, "owner")
	regTestPlayerFile(t, e.dir, regTestUUID, 2586, "minecraft:diamond_sword")
	w := e.do("POST", regTestMagicBase+"/effect-queue", map[string]any{"kind": "effect", "effect": "minecraft:speed", "seconds": 30, "level": 2}, c, csrf)
	if w.Code != 200 {
		t.Fatalf("queue without export: %d %s", w.Code, w.Body)
	}
	w = e.do("POST", regTestMagicBase+"/effect-queue", map[string]any{"kind": "effect", "effect": "minecraft:speed", "seconds": 30, "level": 3}, c, csrf)
	if w.Code != 422 || !strings.Contains(w.Body.String(), "up to level 2") {
		t.Fatalf("level above vanilla: %d %s", w.Code, w.Body)
	}
}

func TestMagicOn112NeedsNumericIDsFromExport(t *testing.T) {
	e := setup(t)
	resetRegCache(t)
	e.s.Cfg.Instances[0].MCVersion = "1.12.2"
	c, csrf := e.login(t, "owner")
	regTestUpload(t, e, c, csrf, "1.12.2", apiTestRegistry())
	regTestPlayerFile(t, e.dir, regTestUUID, 1343, "minecraft:diamond_sword")
	body := map[string]any{"kind": "enchant", "slot": 0, "path": []int{0}, "id": "minecraft:diamond_sword", "enchants": map[string]any{"minecraft:sharpness": 5}}
	w := e.do("POST", regTestMagicBase+"/magic", body, c, csrf)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "stores enchantments as numbers") {
		t.Fatalf("1.12 without numeric ids: %d %s", w.Code, w.Body)
	}
	if items := regTestInventory(t, e, c, regTestUUID); len(items) != 1 || len(items[0].Enchants) != 0 {
		t.Fatalf("refused 1.12 enchant changed the item: %+v", items)
	}
	// The same export with the numeric ids from the game lets 1.12 work.
	reg := apiTestRegistry()
	reg["enchantments"] = []any{
		map[string]any{"id": "minecraft:sharpness", "name": "Sharpness", "maxLevel": 5, "supported": []any{"minecraft:diamond_sword"}, "numericId": 16},
	}
	regTestUpload(t, e, c, csrf, "1.12.2", reg)
	w = e.do("POST", regTestMagicBase+"/magic", body, c, csrf)
	if w.Code != 200 {
		t.Fatalf("1.12 enchant with numeric id: %d %s", w.Code, w.Body)
	}
	items := regTestInventory(t, e, c, regTestUUID)
	if len(items) != 1 || items[0].Enchants["#16"] != 5 {
		t.Fatalf("1.12 item after enchant: %+v", items)
	}
}

func TestEffectQueueEndpointsAndOnlineMagic(t *testing.T) {
	e := setup(t)
	resetRegCache(t)
	c, csrf := e.login(t, "owner")
	vc, vcs := e.login(t, "viewer")
	regTestUpload(t, e, c, csrf, "1.21.1", apiTestRegistry())
	regTestPlayerFile(t, e.dir, regTestUUID, 2586, "minecraft:diamond_sword")
	queueURL := regTestMagicBase + "/effect-queue"

	// Offline: the owner can add to the login queue.
	if w := e.do("POST", queueURL, map[string]any{"kind": "effect", "effect": "minecraft:speed", "seconds": 60, "level": 2}, vc, vcs); w.Code != 403 {
		t.Fatalf("viewer queue add %d %s", w.Code, w.Body)
	}
	w := e.do("POST", queueURL, map[string]any{"kind": "effect", "effect": "minecraft:speed", "seconds": 60, "level": 1, "name": "Alex <script>"}, c, csrf)
	if w.Code != 200 {
		t.Fatalf("queue add %d %s", w.Code, w.Body)
	}
	var added struct {
		OK     bool                 `json:"ok"`
		Queued []store.QueuedEffect `json:"queued"`
	}
	decodeBody(t, w, &added)
	if !added.OK || len(added.Queued) != 1 || len(added.Queued[0].ID) != 24 {
		t.Fatalf("queue add answer: %+v", added)
	}
	if added.Queued[0].Name != "" {
		t.Fatalf("unsafe player name was kept for display: %q", added.Queued[0].Name)
	}
	eid := added.Queued[0].ID
	for _, tc := range []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"kind": "effect", "effect": "minecraft:haste", "seconds": 60, "level": 1}, "does not have the effect"},
		{map[string]any{"kind": "effect", "effect": "", "seconds": 0, "level": 0}, "does not have the effect"},
		{map[string]any{"kind": "potion", "potion": "minecraft:healing"}, "does not have the potion"},
	} {
		if w := e.do("POST", queueURL, tc.body, c, csrf); w.Code != 422 {
			t.Fatalf("queue add %v: %d %s", tc.body, w.Code, w.Body)
		}
	}
	if w := e.do("POST", queueURL, map[string]any{"kind": "enchant", "slot": 0}, c, csrf); w.Code != 400 {
		t.Fatalf("enchantments must never be queued: %d %s", w.Code, w.Body)
	}
	if w := e.do("POST", "/api/instances/s1/players/not-a-uuid/effect-queue", map[string]any{"kind": "effect", "effect": "minecraft:speed", "seconds": 60, "level": 1}, c, csrf); w.Code != 400 {
		t.Fatalf("queue add bad uuid %d %s", w.Code, w.Body)
	}
	if q := regTestQueue(t, e, c, regTestUUID); len(q) != 1 || q[0].ID != eid || q[0].Effect != "minecraft:speed" || q[0].Seconds != 60 || q[0].Level != 1 {
		t.Fatalf("queue after add: %+v", q)
	}

	// Cancelling one waiting effect.
	if w := e.do("DELETE", queueURL+"/"+eid, nil, vc, vcs); w.Code != 403 {
		t.Fatalf("viewer cancel %d", w.Code)
	}
	if w := e.do("DELETE", queueURL+"/not-a-queue-id", nil, c, csrf); w.Code != 400 {
		t.Fatalf("bad queue id %d %s", w.Code, w.Body)
	}
	if w := e.do("DELETE", queueURL+"/0123456789abcdef01234567", nil, c, csrf); w.Code != 404 {
		t.Fatalf("unknown queue id %d %s", w.Code, w.Body)
	}
	if w := e.do("DELETE", "/api/instances/s1/players/"+regTestOtherUUID+"/effect-queue/"+eid, nil, c, csrf); w.Code != 404 {
		t.Fatalf("cancel for another player %d %s", w.Code, w.Body)
	}
	if w := e.do("DELETE", queueURL+"/"+eid, nil, c, csrf); w.Code != 204 {
		t.Fatalf("cancel %d %s", w.Code, w.Body)
	}
	if w := e.do("DELETE", queueURL+"/"+eid, nil, c, csrf); w.Code != 404 {
		t.Fatalf("second cancel %d %s", w.Code, w.Body)
	}
	if q := regTestQueue(t, e, c, regTestUUID); len(q) != 0 {
		t.Fatalf("queue after cancel: %+v", q)
	}

	// Now the player is online: RCON answers.
	rec := regTestStartRcon(t, e.dir, map[string]string{"Alex": regTestUUID}, map[string]string{
		"data get entity Alex Inventory[{Slot:0b}]": `{Slot: 0b, id: "minecraft:diamond_sword", count: 1, components: {"minecraft:custom_name": '{"text":"Excalibur"}', "minecraft:damage": 3, "minecraft:enchantments": {levels: {"minecraft:unbreaking": 2}}}}`,
	})
	if w := e.do("POST", queueURL, map[string]any{"kind": "effect", "effect": "minecraft:speed", "seconds": 60, "level": 1}, c, csrf); w.Code != 409 || !strings.Contains(w.Body.String(), "online now") {
		t.Fatalf("queue add while online: %d %s", w.Code, w.Body)
	}

	// Online effect (modded) is given right away, not queued.
	w = e.do("POST", regTestMagicBase+"/magic", map[string]any{"kind": "effect", "effect": "mymod:chill", "seconds": 30, "level": 2, "name": "Alex"}, c, csrf)
	if w.Code != 200 {
		t.Fatalf("online effect: %d %s", w.Code, w.Body)
	}
	var fxAns struct {
		OK      bool                 `json:"ok"`
		Online  bool                 `json:"online"`
		Cleared bool                 `json:"cleared"`
		Queued  []store.QueuedEffect `json:"queued"`
	}
	decodeBody(t, w, &fxAns)
	if !fxAns.OK || !fxAns.Online || fxAns.Cleared || len(fxAns.Queued) != 0 {
		t.Fatalf("online effect answer: %+v", fxAns)
	}
	if !rec.has("effect give Alex mymod:chill 30 1") {
		t.Fatalf("online effect command missing: %v", rec.list())
	}

	// Online potion gives each of its effects.
	w = e.do("POST", regTestMagicBase+"/magic", map[string]any{"kind": "potion", "potion": "minecraft:swiftness"}, c, csrf)
	if w.Code != 200 {
		t.Fatalf("online potion: %d %s", w.Code, w.Body)
	}
	if !rec.has("effect give Alex minecraft:speed 180 0") {
		t.Fatalf("online potion command missing: %v", rec.list())
	}

	// Removing all effects works online.
	w = e.do("POST", regTestMagicBase+"/magic", map[string]any{"kind": "effect", "effect": "", "seconds": 0, "level": 0}, c, csrf)
	if w.Code != 200 {
		t.Fatalf("clear effects: %d %s", w.Code, w.Body)
	}
	fxAns = struct {
		OK      bool                 `json:"ok"`
		Online  bool                 `json:"online"`
		Cleared bool                 `json:"cleared"`
		Queued  []store.QueuedEffect `json:"queued"`
	}{}
	decodeBody(t, w, &fxAns)
	if !fxAns.OK || !fxAns.Online || !fxAns.Cleared {
		t.Fatalf("clear effects answer: %+v", fxAns)
	}
	if !rec.has("effect clear Alex") {
		t.Fatalf("clear command missing: %v", rec.list())
	}

	// Online enchanting rewrites the item the server printed, keeping its other data,
	// and does not touch the saved file or make a backup.
	before, err := os.ReadFile(filepath.Join(e.dir, "world", "playerdata", regTestUUID+".dat"))
	if err != nil {
		t.Fatal(err)
	}
	w = e.do("POST", regTestMagicBase+"/magic", map[string]any{"kind": "enchant", "slot": 0, "ender": false, "path": []int{0}, "id": "minecraft:diamond_sword", "count": 1, "enchants": map[string]any{"minecraft:sharpness": 5}}, c, csrf)
	if w.Code != 200 {
		t.Fatalf("online enchant: %d %s", w.Code, w.Body)
	}
	var enchAns struct {
		OK       bool           `json:"ok"`
		Online   bool           `json:"online"`
		Enchants map[string]int `json:"enchants"`
	}
	decodeBody(t, w, &enchAns)
	if !enchAns.OK || !enchAns.Online || enchAns.Enchants["minecraft:sharpness"] != 5 {
		t.Fatalf("online enchant answer: %+v", enchAns)
	}
	wantCmd := `item replace entity Alex hotbar.0 with minecraft:diamond_sword[minecraft:custom_name="{\"text\":\"Excalibur\"}",minecraft:damage=3,minecraft:enchantments={levels:{"minecraft:sharpness":5}}] 1`
	if !rec.has(wantCmd) {
		t.Fatalf("online enchant command missing.\n got: %v\nwant: %s", rec.list(), wantCmd)
	}
	after, err := os.ReadFile(filepath.Join(e.dir, "world", "playerdata", regTestUUID+".dat"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("online enchant changed the saved file: %v", err)
	}
	if baks, _ := os.ReadDir(filepath.Join(e.s.Cfg.DataDir, "playerdata-backups", "s1")); len(baks) != 0 {
		t.Fatalf("online enchant made an offline backup: %v", baks)
	}
	// The same request is still validated against the registry while online.
	if w := e.do("POST", regTestMagicBase+"/magic", map[string]any{"kind": "enchant", "slot": 0, "id": "minecraft:diamond_sword", "enchants": map[string]any{"minecraft:looting": 1}}, c, csrf); w.Code != 409 {
		t.Fatalf("online unknown enchantment: %d %s", w.Code, w.Body)
	}
}

func TestProcessEffectQueueAppliesOnce(t *testing.T) {
	e := setup(t)
	resetRegCache(t)
	c, csrf := e.login(t, "owner")
	regTestUpload(t, e, c, csrf, "1.21.1", apiTestRegistry())
	rec := regTestStartRcon(t, e.dir, map[string]string{"Alex": regTestUUID}, map[string]string{})
	base := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	add := func(id, uuid, name, effect string, secs, lvl int, at time.Time) {
		t.Helper()
		if err := e.s.Store.AddQueuedEffect(store.QueuedEffect{ID: id, ServerID: "s1", UUID: uuid, Name: name, Effect: effect, Seconds: secs, Level: lvl, CreatedAt: at, CreatedBy: "owner"}); err != nil {
			t.Fatal(err)
		}
	}
	add("a00000000000000000000001", regTestUUID, "Alex", "minecraft:speed", 60, 2, base)
	add("a00000000000000000000002", regTestUUID, "Alex", "minecraft:haste", 60, 1, base.Add(time.Second)) // not on this server's list
	add("a00000000000000000000003", regTestOtherUUID, "Steve", "minecraft:night_vision", 120, 1, base.Add(2*time.Second))
	add("a00000000000000000000004", regTestUUID, "Alex", "minecraft:speed", 30, 1, base.Add(3*time.Second))
	if err := e.s.Store.SetQueuedEffectError("s1", "a00000000000000000000004", "earlier failure"); err != nil {
		t.Fatal(err)
	}

	e.s.ProcessEffectQueue()
	e.s.ProcessEffectQueue() // a second pass must not give anything twice

	applied := 0
	for _, cmd := range rec.list() {
		if strings.HasPrefix(cmd, "effect ") {
			applied++
			if cmd != "effect give Alex minecraft:speed 60 1" {
				t.Fatalf("unexpected effect command %q", cmd)
			}
		}
	}
	if applied != 1 {
		t.Fatalf("applied %d times; commands: %v", applied, rec.list())
	}
	alex := regTestQueue(t, e, c, regTestUUID)
	byID := map[string]store.QueuedEffect{}
	for _, q := range alex {
		byID[q.ID] = q
	}
	if len(alex) != 2 {
		t.Fatalf("Alex's queue after processing: %+v", alex)
	}
	if _, still := byID["a00000000000000000000001"]; still {
		t.Fatal("the applied effect is still in the queue")
	}
	if !strings.Contains(byID["a00000000000000000000002"].Error, "no longer has the effect") {
		t.Fatalf("invalid effect entry: %+v", byID["a00000000000000000000002"])
	}
	if byID["a00000000000000000000004"].Error != "earlier failure" {
		t.Fatalf("failed entry was retried: %+v", byID["a00000000000000000000004"])
	}
	steve := regTestQueue(t, e, c, regTestOtherUUID)
	if len(steve) != 1 || steve[0].Error != "" {
		t.Fatalf("offline player's queue: %+v", steve)
	}
}
