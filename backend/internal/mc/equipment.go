package mc

import "slices"

// 1.21.5 (data version 4325) moved armour and the off hand out of the
// Inventory list into an equipment compound.
const equipmentVersion = 4325

var equipmentSlots = []struct {
	key  string
	slot int
}{{"feet", 100}, {"legs", 101}, {"chest", 102}, {"head", 103}, {"offhand", -106}}

func (c *tag) drop(k string) {
	if _, ok := c.kids[k]; ok {
		delete(c.kids, k)
		c.keys = slices.DeleteFunc(c.keys, func(s string) bool { return s == k })
	}
}

// withEquipment lets change treat equipment like ordinary inventory slots, then
// puts it back where the game expects it. Other equipment keys are kept.
func withEquipment(root *tag, change func(*tag) error) error {
	eq := root.get("equipment")
	if root.get("DataVersion").num() < equipmentVersion && eq == nil {
		return change(root)
	}
	inv := root.ensure("Inventory", 9)
	for _, e := range equipmentSlots {
		it := eq.get(e.key)
		if it == nil || it.t != 10 {
			continue
		}
		inv.list = slices.DeleteFunc(inv.list, func(x *tag) bool { return x.get("Slot").num() == e.slot })
		it.set("Slot", byteTag(e.slot))
		inv.elem = 10
		inv.list = append(inv.list, it)
		eq.drop(e.key)
	}
	if err := change(root); err != nil {
		return err
	}
	inv = root.ensure("Inventory", 9)
	for _, e := range equipmentSlots {
		i := slices.IndexFunc(inv.list, func(x *tag) bool { return x.get("Slot").num() == e.slot })
		if i < 0 {
			continue
		}
		it := inv.list[i]
		inv.remove(i)
		it.drop("Slot")
		root.ensure("equipment", 10).set(e.key, it)
	}
	return nil
}

// withWorn adds worn armour and the off hand (1.21.5+) to an item list.
func withWorn(list []Item, equipment any) []Item {
	eq := obj(equipment)
	for _, e := range equipmentSlots {
		it, ok := readItem(obj(eq[e.key]), 0)
		if !ok {
			continue
		}
		it.Slot = e.slot
		list = append(slices.DeleteFunc(list, func(x Item) bool { return x.Slot == e.slot }), it)
	}
	return list
}
