package mc

// Enchanting that keeps the rest of an item: only the enchantment list or
// component is replaced. Offline saves are edited losslessly after a backup;
// while the player is online the server prints the item as SNBT, the panel
// changes only the enchantments in that text and puts the whole item back.

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"mcpanel/internal/mcversion"
)

// Data versions where the item format changed for enchantments.
const (
	dataVersion113         = 1510 // 1.13: Enchantments list with text ids
	dataVersion1205        = 3837 // 1.20.5: components
	dataVersion1215        = 4325 // 1.21.5: component patch values are unwrapped
	enchantBook            = "enchanted_book"
	enchantmentsComponent  = "minecraft:enchantments"
	storedEnchantsComp     = "minecraft:stored_enchantments"
	enchantmentsListKey    = "Enchantments"
	enchantmentsLegacyKey  = "ench"
	storedEnchantsLegacy   = "StoredEnchantments"
	maxEnchantmentsPerItem = 40
)

// CheckEnchants validates a requested enchantment map against the server's
// registry: every id must be on the list, every level within its real maximum.
func CheckEnchants(reg *Registry, regVersion string, ench map[string]int) (map[string]int, error) {
	if reg == nil || len(reg.Enchantments) == 0 {
		return nil, errors.New(enchantDataMissing(reg))
	}
	if len(ench) < 1 || len(ench) > maxEnchantmentsPerItem {
		return nil, errors.New("choose 1 to 40 enchantments")
	}
	out := make(map[string]int, len(ench))
	for raw, lvl := range ench {
		id := NormalizeID(raw)
		e := reg.Enchant(id)
		if e == nil {
			return nil, fmt.Errorf("this server does not have the enchantment %s", raw)
		}
		if lvl < 1 || lvl > e.MaxLevel {
			return nil, fmt.Errorf("%s can be level 1 to %d on this server", e.Name, e.MaxLevel)
		}
		out[id] = lvl
	}
	if oldVersion(regVersion) {
		// 1.12 and older store enchantments by number; those numbers are only known
		// when the data came from a source that provides them.
		for id := range out {
			if reg.Enchant(id).NumericID == nil {
				return nil, errors.New("this Minecraft version stores enchantments as numbers, but this server's enchantment list has no numbers for them (upload an export that includes numeric ids, or use 1.13 or newer)")
			}
		}
	}
	return out, nil
}

// CheckEnchantItem checks that the item is on the server's own item list.
func CheckEnchantItem(reg *Registry, id string) (string, error) {
	if reg == nil || len(reg.Items) == 0 {
		return "", errors.New("the item list for this server is not loaded; the server's Minecraft version could not be detected")
	}
	id = NormalizeID(id)
	if reg.Item(id) == nil {
		return "", fmt.Errorf("this server does not have the item %s", id)
	}
	return id, nil
}

// CheckEnchantCompat checks that every chosen enchantment can go on the item
// and that no two chosen enchantments exclude each other. Books take any
// enchantment, as in the game.
func CheckEnchantCompat(reg *Registry, item string, ench map[string]int) error {
	item = NormalizeID(item)
	book := item == "minecraft:"+enchantBook || item == enchantBook
	itemName := item
	if it := reg.Item(item); it != nil && it.Name != "" {
		itemName = it.Name
	}
	for _, id := range sortedKeys(ench) {
		e := reg.Enchant(id)
		if e == nil {
			return fmt.Errorf("this server does not have the enchantment %s", id)
		}
		if !book {
			if len(e.Supported) == 0 {
				return fmt.Errorf("this server's data does not say which items can take %s, so it was not enchanted", e.Name)
			}
			if !slices.Contains(e.Supported, item) {
				return fmt.Errorf("%s cannot be put on %s on this server", e.Name, itemName)
			}
		}
		for _, ex := range e.Exclusive {
			if _, both := ench[ex]; both && ex != id {
				other := ex
				if oe := reg.Enchant(ex); oe != nil {
					other = oe.Name
				}
				return fmt.Errorf("%s and %s cannot be on the same item", e.Name, other)
			}
		}
	}
	return nil
}

// NumericEnchantIDs returns the 1.12 numbers for the chosen enchantments.
func NumericEnchantIDs(reg *Registry, ench map[string]int) (map[string]int, error) {
	if reg == nil {
		return nil, errors.New("no enchantment data")
	}
	return numericIDs(reg, ench)
}

// enchantDataMissing explains why enchanting cannot work without enchantment data.
func enchantDataMissing(reg *Registry) string {
	if reg == nil {
		return "no item or enchantment data is loaded for this server; the server's Minecraft version could not be detected"
	}
	if len(reg.Enchantments) == 0 {
		return "enchantments are not available for this server: its Minecraft version could not be detected"
	}
	return "enchantments are not available for this server"
}

// StoresNumericEnchants reports a version that saves enchantments as numbers.
func StoresNumericEnchants(v string) bool { return oldVersion(v) }

// oldVersion reports a 1.12 or older version string.
func oldVersion(v string) bool {
	return mcversion.Parse(v).Before(13, 0)
}

func numericIDs(reg *Registry, ench map[string]int) (map[string]int, error) {
	out := map[string]int{}
	for id := range ench {
		e := reg.Enchant(id)
		if e == nil || e.NumericID == nil {
			return nil, fmt.Errorf("this server's data has no 1.12 number for %s", id)
		}
		out[id] = *e.NumericID
	}
	return out, nil
}

func shortTag(v int) *tag { return &tag{t: 2, raw: []byte{byte(v >> 8), byte(v)}} }

// setTagEnchants replaces the enchantments of one item tag tree.
func setTagEnchants(root *tag, l Loc, id string, ench map[string]int, numeric map[string]int) error {
	dv := root.get("DataVersion").num()
	if dv <= 0 {
		return errors.New("this player file does not say which Minecraft version made it, so its enchantments cannot be edited safely")
	}
	s, err := locate(root, l)
	if err != nil {
		return err
	}
	if s.item == nil {
		return errors.New("that slot is empty now; refresh the inventory and try again")
	}
	got := s.item.get("id").str()
	if NormalizeID(got) != id {
		return errors.New("the slot changed since the inventory was shown; refresh and try again")
	}
	book := strings.HasSuffix(got, ":"+enchantBook) || got == enchantBook
	ids := sortedKeys(ench)
	switch {
	case dv >= dataVersion1215, dv >= dataVersion1205:
		comps := s.item.ensure("components", 10)
		key := enchantmentsComponent
		if book {
			key = storedEnchantsComp
		}
		if dv >= dataVersion1215 {
			c := comp()
			for _, k := range ids {
				c.set(k, intTag(ench[k]))
			}
			comps.set(key, c)
		} else {
			c := comps.get(key)
			if c == nil || c.t != 10 {
				c = comp()
			}
			levels := comp()
			for _, k := range ids {
				levels.set(k, intTag(ench[k]))
			}
			c.set("levels", levels)
			comps.set(key, c)
		}
		return nil
	case dv >= dataVersion113:
		t := s.item.ensure("tag", 10)
		list := &tag{t: 9, elem: 10}
		for _, k := range ids {
			e := comp()
			e.set("id", strTag(k))
			e.set("lvl", shortTag(ench[k]))
			list.list = append(list.list, e)
		}
		t.set(enchantmentsListKey, list)
		return nil
	default:
		t := s.item.ensure("tag", 10)
		list := &tag{t: 9, elem: 10}
		for _, k := range ids {
			n, ok := numeric[k]
			if !ok {
				return fmt.Errorf("no 1.12 number is known for %s", k)
			}
			e := comp()
			e.set("id", shortTag(n))
			e.set("lvl", shortTag(ench[k]))
			list.list = append(list.list, e)
		}
		// Books keep their enchantments under StoredEnchantments, other items
		// under ench. Remove the other key so older bad edits cannot linger.
		key, other := enchantmentsLegacyKey, storedEnchantsLegacy
		if book {
			key, other = storedEnchantsLegacy, enchantmentsLegacyKey
		}
		t.set(key, list)
		t.del(other)
		return nil
	}
}

// EnchantFile changes only the enchantments of an offline player's item.
// The slot must still hold the same item; the player file is backed up first.
func EnchantFile(dir, uuid string, l Loc, id string, ench map[string]int, numeric map[string]int, backupDir string) error {
	id = NormalizeID(id)
	if !itemIDRe.MatchString(id) || len(ench) < 1 || len(ench) > maxEnchantmentsPerItem {
		return errors.New("invalid item or enchantments")
	}
	return rewrite(dir, uuid, backupDir, func(root *tag) error {
		return setTagEnchants(root, l, id, ench, numeric)
	})
}

// charmFormat describes the enchantment storage for a version string.
type charmFormat struct{ modern, patch bool }

func charmFormatOf(mcVersion string) charmFormat {
	v := mcversion.Parse(mcVersion)
	return charmFormat{modern: v.AtLeast(20, 5), patch: v.AtLeast(21, 5)}
}

// liveEnchantCommand builds the command that puts one item back with new
// enchantments, keeping the item's other data exactly as the server printed it.
func liveEnchantCommand(mcVersion, player, slot, raw string, expectID string, ench map[string]int, numeric map[string]int) (string, error) {
	root, err := parseTypedSNBT(raw)
	if err != nil || root.kind != 'c' {
		return "", errors.New("could not read this item's data from the server, so it was not changed")
	}
	idNode := root.get("id")
	if idNode == nil || idNode.kind != 's' || !itemIDRe.MatchString(idNode.str()) {
		return "", errors.New("could not read this item's id from the server, so it was not changed")
	}
	id := NormalizeID(idNode.str())
	if id != expectID {
		return "", errors.New("the slot changed since the inventory was shown; refresh and try again")
	}
	book := strings.HasSuffix(id, ":"+enchantBook) || id == enchantBook
	v := mcversion.Parse(mcVersion)
	if !v.Known {
		return "", mcversion.ErrUnknown
	}
	if v.Before(13, 0) {
		return "", errors.New("on 1.12 the panel cannot read and rewrite an item while the player is online; ask the player to log out, then enchant the saved item")
	}
	f := charmFormatOf(mcVersion)
	ids := sortedKeys(ench)
	if f.modern {
		count, ok := root.get("count").num()
		if !ok {
			count = 1
		}
		if count < 1 || count > 99 {
			return "", errors.New("this item's stack size is outside what the panel can write")
		}
		comps := root.get("components")
		if comps == nil {
			comps = &snbtNode{kind: 'c', kids: map[string]*snbtNode{}}
		}
		if comps.kind != 'c' {
			return "", errors.New("this item's data has an unexpected shape, so it was not changed")
		}
		key := enchantmentsComponent
		if book {
			key = storedEnchantsComp
		}
		if f.patch {
			c := &snbtNode{kind: 'c', kids: map[string]*snbtNode{}}
			for _, k := range ids {
				c.set(k, numNode(ench[k]))
			}
			comps.set(key, c)
		} else {
			c := comps.get(key)
			if c == nil || c.kind != 'c' {
				c = &snbtNode{kind: 'c', kids: map[string]*snbtNode{}}
			}
			levels := &snbtNode{kind: 'c', kids: map[string]*snbtNode{}}
			for _, k := range ids {
				levels.set(k, numNode(ench[k]))
			}
			c.set("levels", levels)
			comps.set(key, c)
		}
		var arg strings.Builder
		arg.WriteString(id)
		arg.WriteByte('[')
		first := true
		for _, k := range comps.keys {
			v, ok := comps.kids[k]
			if !ok || !strings.Contains(k, ":") {
				continue
			}
			if !first {
				arg.WriteByte(',')
			}
			first = false
			arg.WriteString(k)
			arg.WriteByte('=')
			v.write(&arg)
		}
		arg.WriteByte(']')
		return fmt.Sprintf("item replace entity %s %s with %s %d", player, slot, arg.String(), count), nil
	}
	// 1.13 to 1.20.4: the item's data sits in a "tag" compound.
	tn := root.get("tag")
	if tn == nil {
		tn = &snbtNode{kind: 'c', kids: map[string]*snbtNode{}}
	}
	if tn.kind != 'c' {
		return "", errors.New("this item's data has an unexpected shape, so it was not changed")
	}
	list := &snbtNode{kind: 'l'}
	for _, k := range ids {
		e := &snbtNode{kind: 'c', kids: map[string]*snbtNode{}}
		e.set("id", strNode(k))
		e.set("lvl", shortNumNode(ench[k]))
		list.list = append(list.list, e)
	}
	tn.set(enchantmentsListKey, list)
	count, ok := root.get("Count").num()
	if !ok {
		count = 1
	}
	arg := id + tn.String()
	if v.AtLeast(17, 0) {
		return fmt.Sprintf("item replace entity %s %s with %s %d", player, slot, arg, count), nil
	}
	return fmt.Sprintf("replaceitem entity %s %s %s %d", player, slot, arg, count), nil
}

// readLiveItem asks the running server for one slot's item as SNBT text.
// An empty string means the slot is empty.
func readLiveItem(ask func(string) (string, error), player string, l Loc) (string, error) {
	where := "Inventory"
	if l.Ender {
		where = "EnderItems"
	}
	get := func(path string) (string, error) {
		r, err := ask(fmt.Sprintf("data get entity %s %s", player, path))
		if err != nil {
			return "", err
		}
		if strings.HasPrefix(r, "Found no elements") {
			return "", nil
		}
		_, v, ok := strings.Cut(r, "entity data: ")
		if !ok {
			return "", errors.New("could not read that slot")
		}
		return strings.TrimSpace(v), nil
	}
	raw, err := get(fmt.Sprintf("%s[{Slot:%db}]", where, l.Path[0]))
	if err != nil || raw != "" || l.Ender {
		return raw, err
	}
	// 1.21.5+ keeps armour and the off hand in an equipment compound.
	for _, e := range equipmentSlots {
		if e.slot != l.Path[0] {
			continue
		}
		return get("equipment." + e.key)
	}
	return "", nil
}

// withPlayer finds an online player by uuid and runs work with their name and
// a function for extra RCON commands on the same connection.
func withPlayer(dir, uuid string, work func(player string, ask func(string) (string, error)) error) error {
	c, ok := dial(dir)
	if !ok {
		return errors.New("this needs the server running with RCON on")
	}
	defer c.Close()
	_, list, err := rconSend(c, 2, 2, "list uuids")
	if err != nil {
		return err
	}
	n := int32(2)
	ask := func(command string) (string, error) {
		n++
		_, r, err := rconSend(c, n, 2, command)
		return r, err
	}
	for _, m := range listRe.FindAllStringSubmatch(list, -1) {
		if m[2] != uuid {
			continue
		}
		return work(m[1], ask)
	}
	return errors.New("the player must be online")
}

// commandOK reports the usual "it worked" replies from item and effect commands.
func commandOK(r string) bool {
	for _, ok := range []string{"Replaced", "Applied", "Removed", "Given", "Took"} {
		if strings.HasPrefix(r, ok) {
			return true
		}
	}
	return false
}

// EnchantOnline rewrites an online player's item in place so its enchantments
// change and everything else in the item stays.
func EnchantOnline(dir, uuid, mcVersion string, l Loc, id string, ench map[string]int, numeric map[string]int) error {
	id = NormalizeID(id)
	if len(l.Path) != 1 || slotName(l.Path[0], l.Ender) == "" || !itemIDRe.MatchString(id) || len(ench) < 1 || len(ench) > maxEnchantmentsPerItem {
		return errors.New("invalid slot, item or enchantments")
	}
	if !mcversion.Parse(mcVersion).Known {
		return mcversion.ErrUnknown
	}
	if oldVersion(mcVersion) {
		return errors.New("on 1.12 the panel cannot rewrite an item while the player is online; ask the player to log out, then enchant the saved item")
	}
	return withPlayer(dir, uuid, func(player string, ask func(string) (string, error)) error {
		raw, err := readLiveItem(ask, player, l)
		if err != nil {
			return err
		}
		if raw == "" {
			return errors.New("that slot is empty now; refresh the inventory and try again")
		}
		line, err := liveEnchantCommand(mcVersion, player, slotName(l.Path[0], l.Ender), raw, id, ench, numeric)
		if err != nil {
			return err
		}
		if len(line) > maxCommand {
			return errors.New("this item has too much custom data to rewrite while the player is online; ask the player to log out, then enchant the saved item")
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

// ForPlayer runs one built command for an online player. ask runs extra RCON
// commands on the same connection, e.g. to check a slot first.
func ForPlayer(dir, uuid string, build func(player string, ask func(string) (string, error)) (string, error)) error {
	return withPlayer(dir, uuid, func(player string, ask func(string) (string, error)) error {
		line, err := build(player, ask)
		if err != nil {
			return err
		}
		if len(line) > maxCommand {
			return errors.New("too many enchantments at once")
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

// OnlinePlayers lists names and uuids of everyone on the running server.
func OnlinePlayers(dir string) (map[string]string, bool) {
	c, ok := dial(dir)
	if !ok {
		return nil, false
	}
	defer c.Close()
	_, list, err := rconSend(c, 2, 2, "list uuids")
	if err != nil {
		return nil, false
	}
	out := map[string]string{}
	for _, m := range listRe.FindAllStringSubmatch(list, -1) {
		out[m[2]] = m[1]
	}
	return out, true
}

// ApplyEffect applies one already-validated effect to an online player.
func ApplyEffect(dir, uuid, mcVersion, effect string, seconds, level int) error {
	return ApplyEffects(dir, uuid, mcVersion, []EffectApply{{Effect: effect, Seconds: seconds, Level: level}})
}

// EffectApply is one effect to give to an online player.
type EffectApply struct {
	Effect  string
	Seconds int
	Level   int
}

// ApplyEffects gives several effects (a potion) to an online player.
func ApplyEffects(dir, uuid, mcVersion string, list []EffectApply) error {
	if len(list) == 0 {
		return errors.New("no effects chosen")
	}
	return withPlayer(dir, uuid, func(player string, ask func(string) (string, error)) error {
		for _, fx := range list {
			line, err := EffectCommand(mcVersion, player, fx.Effect, fx.Seconds, fx.Level)
			if err != nil {
				return err
			}
			if len(line) > maxCommand {
				return errors.New("effect command is too long")
			}
			r, err := ask(line)
			if err != nil {
				return err
			}
			if !commandOK(r) {
				return errors.New("server said: " + r)
			}
		}
		return nil
	})
}

// ClearEffects removes all effects from an online player.
func ClearEffects(dir, uuid, mcVersion string) error {
	return withPlayer(dir, uuid, func(player string, ask func(string) (string, error)) error {
		line, err := EffectCommand(mcVersion, player, "", 0, 0)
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
