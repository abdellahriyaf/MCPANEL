package mc

import "testing"

func TestBundleLimit(t *testing.T) {
	item := func(slot int, id string, n int) *tag {
		it := comp()
		it.set("Slot", byteTag(slot))
		it.set("id", strTag("minecraft:"+id))
		it.set("Count", byteTag(n))
		return it
	}
	root := comp()
	root.set("Inventory", &tag{t: 9, elem: 10, list: []*tag{item(0, "bundle", 1), item(1, "dirt", 50), item(2, "dirt", 30), item(3, "stone_sword", 1)}})
	in := func(i int) Loc { return Loc{Path: []int{0, i}} }
	if err := move(root, Loc{Path: []int{1}}, in(0)); err != nil {
		t.Fatal(err)
	}
	if err := move(root, Loc{Path: []int{3}}, in(1)); err != errBundleFull {
		t.Fatal("sword fit", err)
	}
	if err := move(root, Loc{Path: []int{2}}, in(1)); err != nil {
		t.Fatal(err) // 14 of 30 fit
	}
	s, _ := locate(root, Loc{Path: []int{2}})
	if countOf(s.item) != 16 {
		t.Fatal(countOf(s.item))
	}
}
