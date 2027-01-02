package mc

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Minimal read-only NBT decoder (gzip, big-endian) with size and depth limits.

type nbtR struct {
	r *bytes.Reader // the whole document, so declared lengths can be checked
	// nodes is how many values may still be decoded.
	nodes int
	// longs, bytes and ints keep those arrays (the world map needs them).
	// Other arrays are always skipped.
	longs, bytes, ints bool
}

func (n *nbtR) b() (byte, error) { return n.r.ReadByte() }
func (n *nbtR) full(p []byte) error {
	_, err := io.ReadFull(n.r, p)
	return err
}
func (n *nbtR) u16() (uint16, error) {
	var x [2]byte
	if err := n.full(x[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint16(x[:]), nil
}
func (n *nbtR) u32() (uint32, error) {
	var x [4]byte
	if err := n.full(x[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint32(x[:]), nil
}
func (n *nbtR) u64() (uint64, error) {
	var x [8]byte
	if err := n.full(x[:]); err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint64(x[:]), nil
}
func (n *nbtR) str() (string, error) {
	l, err := n.u16()
	if err != nil {
		return "", err
	}
	b := make([]byte, l)
	return string(b), n.full(b)
}

var errNBT = errors.New("invalid NBT data")

// maxDocNodes limits the values in one document (one file or one chunk).
const maxDocNodes = 1 << 20

func (n *nbtR) payload(t byte, depth int) (any, error) {
	n.nodes--
	if depth > 32 || n.nodes < 0 {
		return nil, errNBT
	}
	switch t {
	case 1:
		v, err := n.b()
		return int64(int8(v)), err
	case 2:
		v, err := n.u16()
		return int64(int16(v)), err
	case 3:
		v, err := n.u32()
		return int64(int32(v)), err
	case 4:
		v, err := n.u64()
		return int64(v), err
	case 5:
		v, err := n.u32()
		return float64(math.Float32frombits(v)), err
	case 6:
		v, err := n.u64()
		return math.Float64frombits(v), err
	case 7, 11, 12:
		l, err := n.u32()
		if err != nil {
			return nil, errNBT
		}
		size := map[byte]int64{7: 1, 11: 4, 12: 8}[t]
		if int64(l)*size > int64(n.r.Len()) {
			return nil, errNBT // more than the data holds; allocate nothing
		}
		switch {
		case t == 7 && n.bytes:
			out := make([]byte, l)
			return out, n.full(out)
		case t == 11 && n.ints:
			out := make([]int32, l)
			for i := range out {
				v, err := n.u32()
				if err != nil {
					return nil, err
				}
				out[i] = int32(v)
			}
			return out, nil
		case t == 12 && n.longs:
			out := make([]int64, l)
			for i := range out {
				v, err := n.u64()
				if err != nil {
					return nil, err
				}
				out[i] = int64(v)
			}
			return out, nil
		}
		_, err = n.r.Seek(int64(l)*size, io.SeekCurrent) // arrays are skipped, not materialised
		return nil, err
	case 8:
		return n.str()
	case 9:
		et, err := n.b()
		if err != nil {
			return nil, err
		}
		l, err := n.u32()
		if err != nil || l > 1<<20 || int(l) > n.r.Len() {
			return nil, errNBT
		}
		out := make([]any, 0, min(int(l), 1024))
		for i := 0; i < int(l); i++ {
			v, err := n.payload(et, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, nil
	case 10:
		m := map[string]any{}
		for {
			tt, err := n.b()
			if err != nil {
				return nil, err
			}
			if tt == 0 {
				return m, nil
			}
			name, err := n.str()
			if err != nil {
				return nil, err
			}
			v, err := n.payload(tt, depth+1)
			if err != nil {
				return nil, err
			}
			m[name] = v
		}
	}
	return nil, errNBT
}

// ParseNBT decodes a gzip-compressed NBT file into its root compound.
func ParseNBT(r io.Reader) (map[string]any, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, errNBT
	}
	data, err := io.ReadAll(io.LimitReader(gz, 16<<20))
	if err != nil {
		return nil, errNBT
	}
	n := &nbtR{r: bytes.NewReader(data), nodes: maxDocNodes}
	t, err := n.b()
	if err != nil || t != 10 {
		return nil, errNBT
	}
	if _, err := n.str(); err != nil {
		return nil, errNBT
	}
	v, err := n.payload(10, 0)
	if err != nil {
		return nil, errNBT
	}
	return v.(map[string]any), nil
}

// ---- player inventory ----

type Item struct {
	Slot     int            `json:"slot"`
	ID       string         `json:"id"`
	Count    int            `json:"count"`
	Tags     string         `json:"tags,omitempty"`
	Kind     string         `json:"kind,omitempty"` // "box" or "bundle"
	Items    []Item         `json:"items,omitempty"`
	Art      string         `json:"art,omitempty"`      // picture name for pre-1.13 items
	Enchants map[string]int `json:"enchants,omitempty"` // "minecraft:sharpness" or "#16" (1.12 number) to level
	Data     bool           `json:"data,omitempty"`     // carries more than id and count, so it cannot be copied by id
}
type Inventory struct {
	Items      []Item  `json:"items"`
	EnderChest []Item  `json:"enderChest"`
	Health     float64 `json:"health"`
	Food       int     `json:"food"`
	XPLevel    int     `json:"xpLevel"`
	GameMode   int     `json:"gameMode"`
	Saved      string  `json:"saved"`              // file modification time
	ReadOnly   bool    `json:"readOnly,omitempty"` // newer save layout, viewing only
}

var UUIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func items(v any) []Item { return itemList(v, 0) }

func itemList(v any, depth int) []Item {
	out := []Item{}
	l, _ := v.([]any)
	for _, x := range l {
		m := obj(x)
		if it, ok := readItem(m, depth); ok {
			slot, _ := m["Slot"].(int64)
			it.Slot = int(slot)
			out = append(out, it)
		}
	}
	return out
}

// readItem reads one item, including what a shulker box or bundle holds.
func readItem(m map[string]any, depth int) (Item, bool) {
	id, _ := m["id"].(string)
	if n, ok := m["id"].(int64); ok && n > 0 {
		id = "legacy_id_" + strconv.FormatInt(n, 10) // very old saves use numbers
	}
	if id == "" {
		return Item{}, false
	}
	c, ok := m["count"].(int64)
	if !ok {
		c, ok = m["Count"].(int64)
	}
	if !ok {
		c = 1
	}
	it := Item{ID: id, Count: int(c), Tags: itemTags(m), Enchants: itemEnchants(m)}
	it.Data = len(obj(m["components"])) > 0 || len(obj(m["tag"])) > 0
	if d, ok := m["Damage"].(int64); ok {
		it.Art = legacyArt(id, d)
		it.Data = it.Data || d != 0
	}
	if depth > 10 {
		return it, true
	}
	comps, t := obj(m["components"]), obj(m["tag"])
	switch {
	case strings.HasSuffix(id, "shulker_box"):
		it.Kind, it.Items = "box", []Item{}
		if l, ok := comps["minecraft:container"].([]any); ok {
			for _, e := range l {
				if child, ok := readItem(obj(obj(e)["item"]), depth+1); ok {
					slot, _ := obj(e)["slot"].(int64)
					child.Slot = int(slot)
					it.Items = append(it.Items, child)
				}
			}
		} else {
			it.Items = itemList(obj(t["BlockEntityTag"])["Items"], depth+1)
		}
	case strings.HasSuffix(id, "bundle"):
		it.Kind, it.Items = "bundle", []Item{}
		l, ok := comps["minecraft:bundle_contents"].([]any)
		if !ok {
			l, _ = t["Items"].([]any)
		}
		for i, e := range l { // bundles are addressed by position
			if child, ok := readItem(obj(e), depth+1); ok {
				child.Slot = i
				it.Items = append(it.Items, child)
			}
		}
	}
	return it, true
}

// itemEnchants reads an item's enchantments from whatever layout the save uses.
func itemEnchants(m map[string]any) map[string]int {
	out := map[string]int{}
	addList := func(v any, numeric bool) {
		l, _ := v.([]any)
		for _, x := range l {
			e := obj(x)
			lvl, _ := e["lvl"].(int64)
			if lvl <= 0 {
				continue
			}
			switch id := e["id"].(type) {
			case string:
				out[id] = int(lvl)
			case int64:
				if numeric {
					out["#"+strconv.FormatInt(id, 10)] = int(lvl)
				}
			}
		}
	}
	addComp := func(v any, old bool) {
		c := obj(v)
		levels := obj(c["levels"])
		if len(levels) == 0 && !old {
			levels = c
		}
		for k, lv := range levels {
			if lvl, ok := lv.(int64); ok && lvl > 0 && strings.Contains(k, ":") {
				out[k] = int(lvl)
			}
		}
	}
	if comps := obj(m["components"]); len(comps) > 0 {
		for _, k := range []string{"minecraft:enchantments", "minecraft:stored_enchantments"} {
			if v, ok := comps[k]; ok {
				c := obj(v)
				_, wrapped := c["levels"]
				addComp(v, wrapped)
			}
		}
	}
	if t := obj(m["tag"]); len(t) > 0 {
		addList(t["Enchantments"], false)
		addList(t["ench"], true)
		// 1.8 to 1.12 books store their enchantments under StoredEnchantments;
		// read last so a stray old ench tag cannot hide them.
		addList(t["StoredEnchantments"], true)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ReadInventory reads the player file (see playerRel). Data is as of the server's last save.
func ValidUUID(uuid string) bool { return UUIDRe.MatchString(uuid) }

func ReadInventory(dir, uuid string) (*Inventory, error) {
	if !UUIDRe.MatchString(uuid) {
		return nil, errors.New("invalid player id")
	}
	level := "world"
	if p, err := ReadProperties(dir); err == nil && p["level-name"] != "" {
		level = p["level-name"]
	}
	f, _, err := openRegular(dir, playerRel(dir, level, uuid), os.O_RDONLY)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("no saved data for this player")
		}
		if errors.Is(err, os.ErrPermission) {
			return nil, errors.New("the panel cannot read this player's save file (permission denied); make the playerdata files group-readable for the panel")
		}
		return nil, errors.New("could not open this player's save file")
	}
	defer f.Close()
	root, err := ParseNBT(f)
	if err != nil {
		return nil, err
	}
	iv := &Inventory{Items: items(root["Inventory"]), EnderChest: items(root["EnderItems"])}
	// 1.21.5 and newer keep armour and the off hand in an equipment compound.
	iv.Items = withWorn(iv.Items, root["equipment"])
	iv.Health, _ = root["Health"].(float64)
	if v, ok := root["foodLevel"].(int64); ok {
		iv.Food = int(v)
	}
	if v, ok := root["XpLevel"].(int64); ok {
		iv.XPLevel = int(v)
	}
	if v, ok := root["playerGameType"].(int64); ok {
		iv.GameMode = int(v)
	}
	if fi, err := f.Stat(); err == nil {
		iv.Saved = fi.ModTime().UTC().Format("2006-01-02T15:04:05Z")
	}
	return iv, nil
}

// PlayerIDs maps name -> uuid from usercache.json.
func PlayerIDs(dir string) map[string]string {
	out := map[string]string{}
	f, _, err := openRegular(dir, "usercache.json", os.O_RDONLY)
	if err != nil {
		return out
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if err != nil || len(b) > 4<<20 {
		return out
	}
	var l []struct{ Name, UUID string }
	if json.Unmarshal(b, &l) != nil {
		return out
	}
	for _, x := range l {
		if UUIDRe.MatchString(x.UUID) && x.Name != "" {
			out[x.Name] = x.UUID
		}
	}
	return out
}
