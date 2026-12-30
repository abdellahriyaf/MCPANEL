package mc

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"mcpanel/internal/mcversion"
)

// Lossless NBT tree for editing: every tag keeps its type and order, arrays stay raw.
type tag struct {
	t    byte
	raw  []byte // scalars, strings and arrays, exactly as stored
	elem byte   // list element type
	list []*tag
	keys []string
	kids map[string]*tag
}

func comp() *tag { return &tag{t: 10, kids: map[string]*tag{}} }
func (c *tag) get(k string) *tag {
	if c == nil || c.t != 10 {
		return nil
	}
	return c.kids[k]
}
func (c *tag) set(k string, v *tag) {
	if _, ok := c.kids[k]; !ok {
		c.keys = append(c.keys, k)
	}
	c.kids[k] = v
}
func byteTag(v int) *tag { return &tag{t: 1, raw: []byte{byte(int8(v))}} }
func intTag(v int) *tag {
	return &tag{t: 3, raw: binary.BigEndian.AppendUint32(nil, uint32(int32(v)))}
}
func strTag(s string) *tag {
	return &tag{t: 8, raw: append(binary.BigEndian.AppendUint16(nil, uint16(len(s))), s...)}
}
func (c *tag) num() int {
	if c == nil {
		return 0
	}
	switch c.t {
	case 1:
		return int(int8(c.raw[0]))
	case 2:
		return int(int16(binary.BigEndian.Uint16(c.raw)))
	case 3:
		return int(int32(binary.BigEndian.Uint32(c.raw)))
	}
	return 0
}
func (c *tag) str() string {
	if c == nil || c.t != 8 {
		return ""
	}
	return string(c.raw[2:])
}

func take(r *bytes.Reader, n int) ([]byte, error) {
	if n < 0 || n > r.Len() {
		return nil, errNBT
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}

func decodeTag(r *bytes.Reader, t byte, depth int) (*tag, error) {
	if depth > 64 {
		return nil, errNBT
	}
	x := &tag{t: t}
	var err error
	switch t {
	case 1, 2, 3, 4, 5, 6:
		x.raw, err = take(r, []int{0, 1, 2, 4, 8, 4, 8}[t])
	case 8, 7, 11, 12:
		head := 4
		if t == 8 {
			head = 2
		}
		h, e := take(r, head)
		if e != nil {
			return nil, e
		}
		n := 0
		for _, b := range h {
			n = n<<8 | int(b)
		}
		size := 1
		if t == 11 {
			size = 4
		} else if t == 12 {
			size = 8
		}
		if n > 1<<24 {
			return nil, errNBT
		}
		body, e := take(r, n*size)
		x.raw, err = append(h, body...), e
	case 9:
		h, e := take(r, 5)
		if e != nil {
			return nil, e
		}
		x.elem = h[0]
		n := int(binary.BigEndian.Uint32(h[1:]))
		if n < 0 || n > r.Len() {
			return nil, errNBT
		}
		for i := 0; i < n; i++ {
			v, e := decodeTag(r, x.elem, depth+1)
			if e != nil {
				return nil, e
			}
			x.list = append(x.list, v)
		}
	case 10:
		x.kids = map[string]*tag{}
		for {
			tt, e := r.ReadByte()
			if e != nil {
				return nil, e
			}
			if tt == 0 {
				return x, nil
			}
			name, e := decodeTag(r, 8, depth)
			if e != nil {
				return nil, e
			}
			v, e := decodeTag(r, tt, depth+1)
			if e != nil {
				return nil, e
			}
			x.set(name.str(), v)
		}
	default:
		return nil, errNBT
	}
	return x, err
}

func (c *tag) encode(w *bytes.Buffer) {
	switch c.t {
	case 9:
		w.WriteByte(c.elem)
		w.Write(binary.BigEndian.AppendUint32(nil, uint32(len(c.list))))
		for _, v := range c.list {
			v.encode(w)
		}
	case 10:
		for _, k := range c.keys {
			v, ok := c.kids[k]
			if !ok {
				continue
			}
			w.WriteByte(v.t)
			strTag(k).encode(w)
			v.encode(w)
		}
		w.WriteByte(0)
	default:
		w.Write(c.raw)
	}
}

// plain converts to the shape ParseNBT returns, for reading items.
func (c *tag) plain() any {
	switch c.t {
	case 1, 2, 3:
		return int64(c.num())
	case 8:
		return c.str()
	case 9:
		out := []any{}
		for _, v := range c.list {
			out = append(out, v.plain())
		}
		return out
	case 10:
		m := map[string]any{}
		for k, v := range c.kids {
			m[k] = v.plain()
		}
		return m
	case 5, 6:
		return nil
	}
	return nil
}

// Edit sets the item at Path: the player slot, then a slot (shulker box) or
// position (bundle) for each level inside. Count 0 removes it.
type Edit struct {
	Ender bool
	Path  []int
	ID    string
	Count int
}

func (e Edit) valid() bool {
	if len(e.Path) < 1 || len(e.Path) > 12 || e.Count < 0 || e.Count > 99 {
		return false
	}
	return e.Count == 0 || (len(e.ID) <= 100 && itemIDRe.MatchString(e.ID))
}

func (c *tag) ensure(k string, t byte) *tag {
	v := c.get(k)
	if v == nil || v.t != t {
		v = &tag{t: t}
		if t == 10 {
			v = comp()
		}
		c.set(k, v)
	}
	return v
}

func (c *tag) remove(i int) { c.list = append(c.list[:i], c.list[i+1:]...) }

func apply(root *tag, e Edit) error {
	modern := root.get("DataVersion").num() >= mcversion.DataComponents
	name := "Inventory"
	if e.Ender {
		name = "EnderItems"
	}
	if !e.Ender && slotName(e.Path[0], false) == "" || e.Ender && slotName(e.Path[0], true) == "" {
		return errors.New("invalid slot")
	}
	newItem := func() *tag {
		it := comp()
		id := e.ID
		if !strings.Contains(id, ":") {
			id = "minecraft:" + id
		}
		it.set("id", strTag(id))
		if modern {
			it.set("count", intTag(e.Count))
		} else {
			it.set("Count", byteTag(e.Count))
		}
		return it
	}
	// same item: only the count changes, so enchantments and contents survive
	recount := func(it *tag) bool {
		id := e.ID
		if !strings.Contains(id, ":") {
			id = "minecraft:" + id
		}
		if it.get("id").str() != id {
			return false
		}
		if modern {
			it.set("count", intTag(e.Count))
		} else {
			it.set("Count", byteTag(e.Count))
		}
		return true
	}
	list := root.ensure(name, 9)
	bundle, wrapped := false, false // wrapped: modern shulker entries are {slot, item}
	for depth := 0; ; depth++ {
		want, at := e.Path[depth], -1
		var item *tag
		if bundle {
			if want >= 0 && want < len(list.list) {
				at, item = want, list.list[want]
			}
		} else {
			for i, x := range list.list {
				k := "Slot"
				if wrapped {
					k = "slot"
				}
				if x.get(k).num() == want {
					at, item = i, x
					if wrapped {
						item = x.get("item")
					}
					break
				}
			}
		}
		if depth == len(e.Path)-1 {
			if bundle && e.Count > 0 {
				it := newItem()
				rest := used(list)
				if item != nil {
					rest -= countOf(item) * weight(item)
					if item.get("id").str() == it.get("id").str() {
						it = item // keeps its components
					}
				}
				if rest+e.Count*weight(it) > 64 {
					return errBundleFull
				}
			}
			switch {
			case e.Count == 0:
				if at >= 0 {
					list.remove(at)
				}
			case item != nil && recount(item):
			default:
				it := newItem()
				switch {
				case wrapped:
					w := comp()
					w.set("slot", intTag(want))
					w.set("item", it)
					it = w
				case !bundle:
					it.set("Slot", byteTag(want))
				}
				if at >= 0 {
					list.list[at] = it
				} else {
					list.elem = 10
					list.list = append(list.list, it)
				}
			}
			return nil
		}
		if item == nil {
			return errors.New("that box or bundle is no longer there; refresh")
		}
		id := item.get("id").str()
		bundle = strings.HasSuffix(id, "bundle")
		if !bundle && !strings.HasSuffix(id, "shulker_box") {
			return errors.New("only shulker boxes and bundles hold items")
		}
		if !bundle && (e.Path[depth+1] < 0 || e.Path[depth+1] > 26) {
			return errors.New("invalid slot inside the box")
		}
		switch {
		case modern && bundle:
			list, wrapped = item.ensure("components", 10).ensure("minecraft:bundle_contents", 9), false
		case modern:
			list, wrapped = item.ensure("components", 10).ensure("minecraft:container", 9), true
		case bundle:
			list = item.ensure("tag", 10).ensure("Items", 9)
		default:
			list = item.ensure("tag", 10).ensure("BlockEntityTag", 10).ensure("Items", 9)
		}
	}
}

// EditFile changes one item in an offline player's save file, after copying the
// original into backupDir. The caller must make sure the player is offline.
func EditFile(dir, uuid string, e Edit, backupDir string) error {
	if !e.valid() {
		return errors.New("invalid slot, item or count")
	}
	return rewrite(dir, uuid, backupDir, func(root *tag) error { return apply(root, e) })
}

// MoveFile moves an item of an offline player, swapping if the target is taken.
func MoveFile(dir, uuid string, from, to Loc, backupDir string) error {
	return rewrite(dir, uuid, backupDir, func(root *tag) error { return move(root, from, to) })
}

func rewrite(dir, uuid, backupDir string, change func(*tag) error) error {
	if !UUIDRe.MatchString(uuid) {
		return errors.New("invalid player id")
	}
	level := "world"
	if p, err := ReadProperties(dir); err == nil && p["level-name"] != "" {
		level = p["level-name"]
	}
	rel := playerRel(dir, level, uuid)
	f, _, err := openRegular(dir, rel, os.O_RDONLY)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("no saved data for this player")
		}
		if errors.Is(err, os.ErrPermission) {
			return errors.New("the panel cannot read this player's save file (permission denied); make the playerdata files group-readable for the panel")
		}
		return errors.New("could not open this player's save file")
	}
	old, err := io.ReadAll(io.LimitReader(f, 8<<20))
	f.Close()
	if err != nil {
		return err
	}
	gz, err := gzip.NewReader(bytes.NewReader(old))
	if err != nil {
		return errNBT
	}
	data, err := io.ReadAll(io.LimitReader(gz, 16<<20))
	if err != nil || len(data) < 3 || data[0] != 10 {
		return errNBT
	}
	r := bytes.NewReader(data[1:])
	rootName, err := decodeTag(r, 8, 0)
	if err != nil {
		return errNBT
	}
	root, err := decodeTag(r, 10, 0)
	if err != nil || r.Len() != 0 {
		return errNBT
	}
	if err := withEquipment(root, change); err != nil {
		return err
	}
	out := bytes.NewBuffer([]byte{10})
	rootName.encode(out)
	root.encode(out)
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	zw.Write(out.Bytes())
	if err := zw.Close(); err != nil {
		return err
	}
	if _, err := ParseNBT(bytes.NewReader(packed.Bytes())); err != nil {
		return errors.New("edit produced unreadable data; nothing changed")
	}
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return err
	}
	bak := filepath.Join(backupDir, uuid+"-"+time.Now().UTC().Format("20060102-150405.000000000")+".dat")
	if err := os.WriteFile(bak, old, 0o600); err != nil {
		return errors.New("could not back up the player file; nothing changed")
	}
	// Written in place so the game keeps ownership of the file.
	w, _, err := openRegular(dir, rel, os.O_WRONLY)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return errors.New("the panel cannot write this player file (permission denied); the playerdata files need group write for the panel (see docs/SYSTEMD.md)")
		}
		return errors.New("the panel may not write this player file: " + err.Error())
	}
	_, err = w.Write(packed.Bytes())
	if err == nil {
		err = w.Truncate(int64(packed.Len()))
	}
	if err == nil {
		err = w.Sync()
	}
	if err != nil {
		// Put the original back through the same handle.
		if _, e := w.WriteAt(old, 0); e == nil {
			_ = w.Truncate(int64(len(old)))
		}
		_ = w.Close()
		return errors.New("writing failed; the original was restored, backup kept")
	}
	if err := w.Close(); err != nil {
		return errors.New("writing failed; a backup was kept")
	}
	return nil
}

// PlayerOnline reports whether RCON answered, and whether the player is listed.
func PlayerOnline(dir, uuid string) (online, answered bool) {
	c, ok := dial(dir)
	if !ok {
		return false, false
	}
	defer c.Close()
	_, list, err := rconSend(c, 2, 2, "list uuids")
	if err != nil {
		return false, false
	}
	return strings.Contains(list, "("+uuid+")"), true
}

// Loc is a slot: the player slot, then positions inside boxes and bundles.
type Loc struct {
	Ender bool  `json:"ender"`
	Path  []int `json:"path"`
}

type spot struct {
	list            *tag
	bundle, wrapped bool
	want, at        int
	item            *tag
}

func locate(root *tag, l Loc) (s spot, err error) {
	if len(l.Path) < 1 || len(l.Path) > 12 || slotName(l.Path[0], l.Ender) == "" {
		return s, errors.New("invalid slot")
	}
	modern := root.get("DataVersion").num() >= mcversion.DataComponents
	name := "Inventory"
	if l.Ender {
		name = "EnderItems"
	}
	s.list = root.ensure(name, 9)
	for depth := 0; ; depth++ {
		s.want, s.at, s.item = l.Path[depth], -1, nil
		if s.bundle {
			if s.want >= 0 && s.want < len(s.list.list) {
				s.at, s.item = s.want, s.list.list[s.want]
			}
		} else {
			k := "Slot"
			if s.wrapped {
				k = "slot"
			}
			for i, x := range s.list.list {
				if x.get(k).num() == s.want {
					s.at, s.item = i, x
					if s.wrapped {
						s.item = x.get("item")
					}
					break
				}
			}
		}
		if depth == len(l.Path)-1 {
			return s, nil
		}
		if s.item == nil {
			return s, errors.New("that box or bundle is no longer there; refresh")
		}
		id := s.item.get("id").str()
		s.bundle = strings.HasSuffix(id, "bundle")
		if !s.bundle && !strings.HasSuffix(id, "shulker_box") {
			return s, errors.New("only shulker boxes and bundles hold items")
		}
		if !s.bundle && (l.Path[depth+1] < 0 || l.Path[depth+1] > 26) {
			return s, errors.New("invalid slot inside the box")
		}
		item, wasBundle := s.item, s.bundle
		s.wrapped = false
		switch {
		case modern && wasBundle:
			s.list = item.ensure("components", 10).ensure("minecraft:bundle_contents", 9)
		case modern:
			s.list, s.wrapped = item.ensure("components", 10).ensure("minecraft:container", 9), true
		case wasBundle:
			s.list = item.ensure("tag", 10).ensure("Items", 9)
		default:
			s.list = item.ensure("tag", 10).ensure("BlockEntityTag", 10).ensure("Items", 9)
		}
	}
}

// put places item at the spot, replacing what is there.
func (s spot) put(item *tag) {
	item.del("Slot")
	switch {
	case s.wrapped:
		w := comp()
		w.set("slot", intTag(s.want))
		w.set("item", item)
		item = w
	case !s.bundle:
		item.set("Slot", byteTag(s.want))
	}
	if s.at >= 0 {
		s.list.list[s.at] = item
	} else {
		s.list.elem = 10
		s.list.list = append(s.list.list, item)
	}
}

func (c *tag) del(k string) {
	if _, ok := c.kids[k]; !ok {
		return
	}
	delete(c.kids, k)
	for i, x := range c.keys {
		if x == k {
			c.keys = append(c.keys[:i], c.keys[i+1:]...)
			return
		}
	}
}

func move(root *tag, from, to Loc) error {
	if from.Ender == to.Ender {
		short, long := from.Path, to.Path
		if len(short) > len(long) {
			short, long = long, short
		}
		if slices.Equal(short, long[:len(short)]) {
			if len(short) == len(long) {
				return nil
			}
			return errors.New("an item cannot go inside itself")
		}
	}
	a, err := locate(root, from)
	if err != nil {
		return err
	}
	b, err := locate(root, to)
	if err != nil {
		return err
	}
	if a.item == nil {
		return errors.New("that item is no longer there; refresh")
	}
	isBox := func(t *tag) bool { return strings.HasSuffix(t.get("id").str(), "shulker_box") }
	if len(to.Path) > 1 && isBox(a.item) || len(from.Path) > 1 && b.item != nil && isBox(b.item) {
		return errors.New("shulker boxes cannot go inside boxes or bundles")
	}
	x := a.item
	if a.list != b.list {
		if b.item != nil { // a swap must fit on both sides
			over := func(s spot, in, out *tag) bool {
				return s.bundle && used(s.list)-countOf(out)*weight(out)+countOf(in)*weight(in) > 64
			}
			if over(b, x, b.item) || over(a, b.item, x) {
				return errBundleFull
			}
		} else if b.bundle {
			if n := room(b.list, x); n == 0 {
				return errBundleFull
			} else if n < countOf(x) {
				return spread(root, from, []Loc{to}, n) // only what fits goes in
			}
		}
	}
	if b.item != nil {
		a.put(b.item)
		b.put(x)
		return nil
	}
	b.put(x)
	a.list.remove(a.at) // appending above never shifts a.at
	return nil
}

func (c *tag) setCount(n int, modern bool) {
	if modern {
		c.set("count", intTag(n))
	} else {
		c.set("Count", byteTag(n))
	}
}

// identity is everything about an item except where it is and how many there are.
func identity(t *tag) string {
	c := comp()
	keys := slices.Clone(t.keys)
	slices.Sort(keys)
	for _, k := range keys {
		if v, ok := t.kids[k]; ok && k != "Slot" && k != "count" && k != "Count" {
			c.set(k, v)
		}
	}
	var b bytes.Buffer
	c.encode(&b)
	return b.String()
}

// SpreadFile puts n items from one stack into each target, for as long as the
// stack lasts. Items are only moved, never created.
func SpreadFile(dir, uuid string, from Loc, targets []Loc, n int, backupDir string) error {
	if n < 1 || n > 99 || len(targets) < 1 || len(targets) > 64 {
		return errors.New("invalid amount")
	}
	return rewrite(dir, uuid, backupDir, func(root *tag) error { return spread(root, from, targets, n) })
}

func spread(root *tag, from Loc, targets []Loc, n int) error {
	modern := root.get("DataVersion").num() >= mcversion.DataComponents
	a, err := locate(root, from)
	if err != nil {
		return err
	}
	if a.item == nil {
		return errors.New("that item is no longer there; refresh")
	}
	count := func(t *tag) int {
		v := t.get("count")
		if v == nil {
			v = t.get("Count")
		}
		if v == nil {
			return 1
		}
		return v.num()
	}
	have := count(a.item)
	// the whole stack onto one slot is an ordinary move, which can swap
	if len(targets) == 1 && n >= have {
		b, err := locate(root, targets[0])
		if err != nil {
			return err
		}
		if b.item == nil || identity(b.item) != identity(a.item) {
			return move(root, from, targets[0])
		}
	}
	left := have
	for _, to := range targets {
		if left == 0 {
			break
		}
		if from.Ender == to.Ender {
			if slices.Equal(from.Path, to.Path) {
				continue
			}
			if len(to.Path) > len(from.Path) && slices.Equal(from.Path, to.Path[:len(from.Path)]) {
				return errors.New("an item cannot go inside itself")
			}
		}
		b, err := locate(root, to)
		if err != nil {
			return err
		}
		if len(to.Path) > 1 && strings.HasSuffix(a.item.get("id").str(), "shulker_box") {
			return errors.New("shulker boxes cannot go inside boxes or bundles")
		}
		give := min(n, left)
		if b.bundle && b.list != a.list {
			if give = min(give, room(b.list, a.item)); give == 0 {
				continue
			}
		}
		if b.item != nil {
			if identity(b.item) != identity(a.item) {
				continue
			}
			give = min(give, maxStack(b.item)-count(b.item))
			if give <= 0 {
				continue
			}
			b.item.setCount(count(b.item)+give, modern)
		} else {
			var buf bytes.Buffer
			a.item.encode(&buf)
			c, err := decodeTag(bytes.NewReader(buf.Bytes()), 10, 0)
			if err != nil {
				return errNBT
			}
			c.setCount(give, modern)
			b.put(c)
		}
		left -= give
	}
	if left == have {
		return errors.New("nothing could be placed there")
	}
	if left == 0 {
		a.list.remove(a.at)
	} else {
		a.item.setCount(left, modern)
	}
	return nil
}

// maxStack is the game's stack limit: the item's own component, else by name.
func maxStack(t *tag) int {
	if v := t.get("components").get("minecraft:max_stack_size"); v != nil {
		return v.num()
	}
	id := strings.TrimPrefix(t.get("id").str(), "minecraft:")
	for _, s := range []string{"_sword", "_pickaxe", "_axe", "_shovel", "_hoe", "_helmet", "_chestplate", "_leggings", "_boots", "shulker_box", "bundle", "_boat", "_raft", "minecart", "potion", "_bed", "_horse_armor", "_stew"} {
		if strings.HasSuffix(id, s) {
			return 1
		}
	}
	switch id {
	case "bow", "crossbow", "trident", "shield", "elytra", "mace", "shears", "flint_and_steel", "fishing_rod", "totem_of_undying", "enchanted_book", "water_bucket", "lava_bucket", "milk_bucket", "cake", "saddle":
		return 1
	case "ender_pearl", "snowball", "egg", "bucket", "honey_bottle", "armor_stand", "written_book":
		return 16
	}
	if strings.HasSuffix(id, "_sign") || strings.HasSuffix(id, "_banner") {
		return 16
	}
	return 64
}

// CollectFile gathers identical items onto one slot (the game's double click),
// taking part stacks first. Only the same container (inventory or ender chest).
func CollectFile(dir, uuid string, at Loc, backupDir string) error {
	return rewrite(dir, uuid, backupDir, func(root *tag) error { return collect(root, at) })
}

func collect(root *tag, at Loc) error {
	a, err := locate(root, at)
	if err != nil {
		return err
	}
	if a.item == nil {
		return errors.New("that item is no longer there; refresh")
	}
	modern := root.get("DataVersion").num() >= mcversion.DataComponents
	count := func(t *tag) int {
		if v := t.get("count"); v != nil {
			return v.num()
		}
		if v := t.get("Count"); v != nil {
			return v.num()
		}
		return 1
	}
	name := "Inventory"
	if at.Ender {
		name = "EnderItems"
	}
	list, limit, have := root.get(name), maxStack(a.item), count(a.item)
	for _, full := range []bool{false, true} {
		for i := 0; i < len(list.list) && have < limit; i++ {
			x := list.list[i]
			if x == a.item || identity(x) != identity(a.item) || (count(x) >= limit) != full {
				continue
			}
			give := min(limit-have, count(x))
			have += give
			if give == count(x) {
				list.remove(i)
				i--
			} else {
				x.setCount(count(x)-give, modern)
			}
		}
	}
	a.item.setCount(have, modern)
	return nil
}

// A bundle holds 64 "units", as in the game: a normal item is 1, a 16-stack item 4,
// an unstackable item 64, and a bundle inside is 4 plus its contents.
func countOf(t *tag) int {
	if v := t.get("count"); v != nil {
		return v.num()
	}
	if v := t.get("Count"); v != nil {
		return v.num()
	}
	return 1
}

func weight(t *tag) int {
	if strings.HasSuffix(t.get("id").str(), "bundle") {
		inner := t.get("components").get("minecraft:bundle_contents")
		if inner == nil {
			inner = t.get("tag").get("Items")
		}
		return 4 + used(inner)
	}
	return 64 / min(max(maxStack(t), 1), 64)
}

func used(list *tag) (n int) {
	if list != nil {
		for _, x := range list.list {
			n += countOf(x) * weight(x)
		}
	}
	return n
}

// room is how many more of item fit into the bundle.
func room(list, item *tag) int { return max(0, 64-used(list)) / weight(item) }

var errBundleFull = errors.New("the bundle is full (64 stackable items or one unstackable)")
