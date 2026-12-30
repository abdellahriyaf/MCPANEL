package mc

import "testing"

func TestCollectStopsAtStackLimit(t *testing.T) {
	root, list := comp(), &tag{t: 9, elem: 10}
	root.set("Inventory", list)
	for slot, n := range []int{10, 64, 30} {
		it := comp()
		it.set("Slot", byteTag(slot))
		it.set("id", strTag("minecraft:dirt"))
		it.set("Count", byteTag(n))
		list.list = append(list.list, it)
	}
	if err := collect(root, Loc{Path: []int{0}}); err != nil {
		t.Fatal(err)
	}
	// 10 takes the 30 first, then 24 from the full stack
	if len(list.list) != 2 || list.list[0].get("Count").num() != 64 || list.list[1].get("Count").num() != 40 {
		t.Fatal(len(list.list), list.list[0].get("Count").num())
	}
}
