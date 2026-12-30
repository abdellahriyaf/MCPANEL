package mc

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestEditFileNested(t *testing.T) {
	for _, version := range []int{3465, 3955} { // 1.20.1 and 1.21.1
		dir, bak := t.TempDir(), t.TempDir()
		const id = "123e4567-e89b-12d3-a456-426614174000"
		root := comp()
		root.set("DataVersion", intTag(version))
		root.set("Pos", &tag{t: 11, raw: []byte{0, 0, 0, 1, 0, 0, 0, 7}}) // must survive
		root.set("Inventory", &tag{t: 9})
		out := bytes.NewBuffer([]byte{10, 0, 0})
		root.encode(out)
		var z bytes.Buffer
		w := gzip.NewWriter(&z)
		w.Write(out.Bytes())
		w.Close()
		os.MkdirAll(filepath.Join(dir, "world/playerdata"), 0o700)
		fp := filepath.Join(dir, "world/playerdata", id+".dat")
		os.WriteFile(fp, z.Bytes(), 0o600)
		for _, e := range []Edit{
			{Path: []int{0}, ID: "shulker_box", Count: 1},
			{Path: []int{0, 5}, ID: "bundle", Count: 1},
			{Path: []int{0, 5, 0}, ID: "shulker_box", Count: 1},
			{Path: []int{0, 5, 0, 3}, ID: "diamond", Count: 2},
			{Path: []int{0, 5, 0, 3}, ID: "diamond", Count: 9},
			{Path: []int{0, 6}, ID: "dirt", Count: 4},
			{Path: []int{0, 6}, Count: 0},
			{Ender: true, Path: []int{2}, ID: "stone", Count: 1},
		} {
			if err := EditFile(dir, id, e, bak); err != nil {
				t.Fatal(version, e, err)
			}
		}
		iv, err := ReadInventory(dir, id)
		if err != nil {
			t.Fatal(err)
		}
		box := iv.Items[0]
		if len(box.Items) != 1 || box.Items[0].Slot != 5 || box.Items[0].Items[0].Items[0].Count != 9 || len(iv.EnderChest) != 1 {
			t.Fatalf("%d %+v", version, iv)
		}
		if l, _ := os.ReadDir(bak); len(l) != 8 {
			t.Fatal("backups", len(l))
		}
		// drag the diamonds out to the ender chest (swap), then into an inventory bundle
		deep := Loc{Path: []int{0, 5, 0, 3}}
		if err := MoveFile(dir, id, deep, Loc{Ender: true, Path: []int{2}}, bak); err != nil {
			t.Fatal(err)
		}
		if err := EditFile(dir, id, Edit{Ender: true, Path: []int{4}, ID: "bundle", Count: 1}, bak); err != nil {
			t.Fatal(err)
		}
		if err := MoveFile(dir, id, deep, Loc{Ender: true, Path: []int{4, 0}}, bak); err != nil {
			t.Fatal(err)
		}
		iv, err = ReadInventory(dir, id)
		if err != nil || iv.EnderChest[0].ID != "minecraft:diamond" || iv.EnderChest[0].Count != 9 || iv.EnderChest[1].Items[0].ID != "minecraft:stone" {
			t.Fatalf("%d %v %+v", version, err, iv)
		}
		if MoveFile(dir, id, Loc{Path: []int{0}}, Loc{Path: []int{0, 1}}, bak) == nil {
			t.Fatal("moved a box into itself")
		}
		if EditFile(dir, id, Edit{Path: []int{3, 0}, ID: "dirt", Count: 1}, bak) == nil {
			t.Fatal("edited a missing box")
		}
	}
}

func writePlayerFile(t *testing.T, dir, id string, root *tag) {
	t.Helper()
	out := bytes.NewBuffer([]byte{10, 0, 0})
	root.encode(out)
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	w.Write(out.Bytes())
	w.Close()
	os.MkdirAll(filepath.Join(dir, "world/playerdata"), 0o700)
	if err := os.WriteFile(filepath.Join(dir, "world/playerdata", id+".dat"), z.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInventoryVersions(t *testing.T) {
	const id = "123e4567-e89b-12d3-a456-426614174000"
	// 1.21.5: armour and off hand live in the equipment compound; viewing and editing work.
	dir := t.TempDir()
	item := func(name string) *tag {
		it := comp()
		it.set("id", strTag("minecraft:"+name))
		it.set("count", intTag(1))
		return it
	}
	root := comp()
	root.set("DataVersion", intTag(4325))
	root.set("equipment", comp())
	eq := root.get("equipment")
	eq.set("head", item("diamond_helmet"))
	eq.set("feet", item("netherite_boots"))
	eq.set("offhand", item("shield"))
	slot := comp()
	slot.set("Slot", byteTag(0))
	slot.set("id", strTag("minecraft:bread"))
	slot.set("count", intTag(7))
	root.set("Inventory", &tag{t: 9, elem: 10, list: []*tag{slot}})
	writePlayerFile(t, dir, id, root)
	iv, err := ReadInventory(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if iv.ReadOnly {
		t.Fatal("1.21.5 saves are editable")
	}
	bySlot := map[int]Item{}
	for _, it := range iv.Items {
		bySlot[it.Slot] = it
	}
	if bySlot[103].ID != "minecraft:diamond_helmet" || bySlot[100].ID != "minecraft:netherite_boots" || bySlot[-106].ID != "minecraft:shield" || bySlot[0].Count != 7 {
		t.Fatalf("equipment not shown: %+v", iv.Items)
	}
	// empty the helmet slot, then check the rest is still where the game reads it
	if err := EditFile(dir, id, Edit{Path: []int{103}, Count: 0}, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if iv, err = ReadInventory(dir, id); err != nil || len(iv.Items) != 3 {
		t.Fatal(err, iv)
	}

	// 1.13 string ids with Count/Slot bytes can be viewed and edited.
	dir = t.TempDir()
	old := comp()
	old.set("DataVersion", intTag(1519))
	torch := comp()
	torch.set("id", strTag("minecraft:torch"))
	torch.set("Count", byteTag(12))
	torch.set("Slot", byteTag(4))
	old.set("Inventory", &tag{t: 9, elem: 10, list: []*tag{torch}})
	writePlayerFile(t, dir, id, old)
	if err := EditFile(dir, id, Edit{Path: []int{1}, ID: "diamond", Count: 3}, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	iv, err = ReadInventory(dir, id)
	if err != nil || len(iv.Items) != 2 || iv.Items[1].Slot != 1 || iv.Items[1].Count != 3 || iv.Items[0].Count != 12 {
		t.Fatalf("1.13 inventory: %v %+v", err, iv)
	}
}

// Minecraft writes player saves owner-only (0600) and keeps ownership of them. An offline
// edit must back up the original first and write in place so the mode and owner stay the
// same and the game can still read and write the file.
func TestEditFile0600KeepsModeAndBackup(t *testing.T) {
	const id = "123e4567-e89b-12d3-a456-426614174000"
	dir, bak := t.TempDir(), t.TempDir()
	root := comp()
	root.set("DataVersion", intTag(3955))
	root.set("Inventory", &tag{t: 9})
	writePlayerFile(t, dir, id, root)
	fp := filepath.Join(dir, "world/playerdata", id+".dat")
	if err := os.Chmod(fp, 0o600); err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(fp)
	if err != nil {
		t.Fatal(err)
	}
	if err := EditFile(dir, id, Edit{Path: []int{0}, ID: "diamond", Count: 3}, bak); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(fp)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("player file mode changed: %v %v", st, err)
	}
	files, err := os.ReadDir(bak)
	if err != nil || len(files) != 1 {
		t.Fatalf("backups: %v %v", files, err)
	}
	bp := filepath.Join(bak, files[0].Name())
	got, err := os.ReadFile(bp)
	if err != nil || !bytes.Equal(got, old) {
		t.Fatalf("backup is not the original file: %v", err)
	}
	if bst, err := os.Stat(bp); err != nil || bst.Mode().Perm() != 0o600 {
		t.Fatalf("backup mode: %v %v", bst, err)
	}
	iv, err := ReadInventory(dir, id)
	if err != nil || len(iv.Items) != 1 || iv.Items[0].ID != "minecraft:diamond" || iv.Items[0].Count != 3 {
		t.Fatalf("saved data: %v %+v", err, iv)
	}
}

func TestSNBTNested(t *testing.T) {
	got := snbtItems(`[{Slot: 1b, id: "minecraft:red_shulker_box", count: 1, components: {"minecraft:container": [{slot: 4, item: {id: "minecraft:bundle", count: 1, components: {"minecraft:bundle_contents": [{id: "minecraft:apple", count: 7}]}}}]}}]`)
	if len(got) != 1 || got[0].Items[0].Items[0].Count != 7 {
		t.Fatalf("%+v", got)
	}
}

func TestSpreadNeverCreates(t *testing.T) {
	root := comp()
	root.set("DataVersion", intTag(3955))
	at := func(n int) Loc { return Loc{Path: []int{n}} }
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(apply(root, Edit{Path: []int{0}, ID: "dirt", Count: 5}))
	must(spread(root, at(0), []Loc{at(1), at(2), at(3)}, 1))
	must(spread(root, at(1), []Loc{at(2)}, 1)) // merge the whole stack
	got := items(root.get("Inventory").plain())
	total := map[int]int{}
	for _, it := range got {
		total[it.Slot] = it.Count
	}
	if total[0] != 2 || total[2] != 2 || total[3] != 1 || len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	must(spread(root, at(3), []Loc{at(4), at(5)}, 1)) // runs out after the first
	if l := items(root.get("Inventory").plain()); len(l) != 3 {
		t.Fatalf("%+v", l)
	}
}
