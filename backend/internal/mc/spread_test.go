package mc

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// fakeRCON answers each command with reply() and records the commands.
func fakeRCON(t *testing.T, reply func(string) string) (dir string, sent *[]string) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	sent = &[]string{}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			for {
				var n int32
				if binary.Read(c, binary.LittleEndian, &n) != nil || n < 10 {
					break
				}
				b := make([]byte, n)
				if _, err := io.ReadFull(c, b); err != nil {
					break
				}
				out := ""
				if binary.LittleEndian.Uint32(b[4:]) == 2 {
					cmd := string(b[8 : n-2])
					*sent = append(*sent, cmd)
					out = reply(cmd)
				}
				r := make([]byte, 14+len(out))
				binary.LittleEndian.PutUint32(r, uint32(10+len(out)))
				copy(r[4:8], b[:4])
				copy(r[12:], out)
				_, _ = c.Write(r)
			}
			c.Close()
		}
	}()
	dir = t.TempDir()
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	if err := os.WriteFile(filepath.Join(dir, "server.properties"), []byte("enable-rcon=true\nrcon.password=x\nrcon.port="+port+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, sent
}

// remember answers "data get" for slots that replaceitem has filled.
func remember(reply func(string) string) (func(string) string, func()) {
	set := map[string]string{}
	names := map[string]string{"hotbar.1": "1", "inventory.6": "15", "inventory.7": "16"}
	return func(cmd string) string {
		if f := strings.SplitN(cmd, " ", 5); f[0] == "replaceitem" {
			i := strings.LastIndex(f[4], " ")
			item, n := f[4][:i], f[4][i+1:]
			id, tag, ok := strings.Cut(item, "{")
			if ok {
				tag = ", tag: {" + tag
			}
			if s := names[f[3]]; s != "" {
				set[s] = `Alex has the following entity data: {Slot: ` + s + `b, id: "` + id + `", Count: ` + n + `b` + tag + `}`
			}
			return "Replaced a slot"
		}
		for s, v := range set {
			if strings.HasSuffix(cmd, "Inventory[{Slot:"+s+"b}]") {
				return v
			}
		}
		return reply(cmd)
	}, func() { clear(set) }
}

func TestSpreadLive(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	extra := ""
	reply, reset := remember(func(cmd string) string {
		switch {
		case cmd == "list uuids":
			return "There are 1 of a max of 20 players online: Alex (" + id + ")"
		case strings.HasSuffix(cmd, "Inventory[{Slot:14b}]"):
			return `Alex has the following entity data: {count: 5, Slot: 14b, id: "minecraft:dirt"` + extra + `}`
		case strings.HasPrefix(cmd, "data get"):
			return "Found no elements matching Inventory"
		}
		return "Replaced a slot"
	})
	dir, sent := fakeRCON(t, reply)
	from, to := Loc{Path: []int{14}}, []Loc{{Path: []int{15}}, {Path: []int{16}}}
	if err := SpreadLive(dir, id, from, to, 2, ItemReplace); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(*sent, "\n")
	for _, want := range []string{"inventory.6 with minecraft:dirt 2", "inventory.7 with minecraft:dirt 2", "inventory.5 with minecraft:dirt 1"} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
	extra = `, components: {"minecraft:custom_name": '"x"'}`
	*sent = nil
	if err := SpreadLive(dir, id, from, to, 1, ItemReplace); err == nil || strings.Contains(strings.Join(*sent, "\n"), "item replace") {
		t.Fatal("an item with extra data was changed", err)
	}
	// 1.13 to 1.16: replaceitem without the 1.12 "slot." prefix.
	extra = ""
	*sent = nil
	if err := SpreadLive(dir, id, from, to, 2, ReplaceItem); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{
		"replaceitem entity Alex inventory.6 minecraft:dirt 2",
		"replaceitem entity Alex inventory.7 minecraft:dirt 2",
		"replaceitem entity Alex inventory.5 minecraft:dirt 1",
	} {
		if !slices.Contains(*sent, w) {
			t.Fatalf("missing %q in %v", w, *sent)
		}
	}
	// Tag data travels with the item.
	reset()
	extra = `, tag: {Damage: 3}`
	*sent = nil
	if err := SpreadLive(dir, id, from, to, 1, ReplaceItem); err != nil || !slices.Contains(*sent, "replaceitem entity Alex inventory.6 minecraft:dirt{Damage: 3} 1") {
		t.Fatal(err, *sent)
	}
}

func TestMoveSlotLive(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	player := "There are 1 of a max of 20 players online: Alex (" + id + ")"
	slot := func(n int, count int, extra string) string {
		return `Alex has the following entity data: {Slot: ` + strconv.Itoa(n) + `b, id: "minecraft:dirt", Count: ` + strconv.Itoa(count) + `b` + extra + `}`
	}
	target := "Found no elements matching Inventory"
	extra := ""
	reply, reset := remember(func(cmd string) string {
		switch {
		case cmd == "list uuids":
			return player
		case strings.HasSuffix(cmd, "Inventory[{Slot:0b}]"):
			return slot(0, 5, extra)
		case strings.HasSuffix(cmd, "Inventory[{Slot:1b}]"):
			return target
		}
		return "Replaced a slot"
	})
	dir, sent := fakeRCON(t, reply)
	from, to := Loc{Path: []int{0}}, Loc{Path: []int{1}}
	if err := MoveSlot(dir, id, from, to, ItemReplace); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"item replace entity Alex hotbar.1 from entity Alex hotbar.0",
		"item replace entity Alex hotbar.0 with minecraft:air",
	}
	if !slices.Equal(*sent, append([]string{"list uuids", "data get entity Alex Inventory[{Slot:1b}]", "data get entity Alex Inventory[{Slot:0b}]",
		want[0], "data get entity Alex Inventory[{Slot:0b}]"}, want[1])) {
		t.Fatal(*sent)
	}
	// 1.13 to 1.16: read the source, place a plain copy, then empty the source.
	*sent = nil
	if err := MoveSlot(dir, id, from, to, ReplaceItem); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"replaceitem entity Alex hotbar.1 minecraft:dirt 5", "replaceitem entity Alex hotbar.0 minecraft:air 1"} {
		if !slices.Contains(*sent, w) {
			t.Fatalf("missing %q in %v", w, *sent)
		}
	}
	// Names and enchantments travel with the item.
	reset()
	extra = `, tag: {display: {Name: "x"}}`
	*sent = nil
	if err := MoveSlot(dir, id, from, to, ReplaceItem); err != nil || !slices.Contains(*sent, `replaceitem entity Alex hotbar.1 minecraft:dirt{display: {Name: "x"}} 5`) {
		t.Fatal(err, *sent)
	}
	// Mod data outside the tag cannot be copied; the item is left alone.
	reset()
	extra = `, ForgeCaps: {a: 1}`
	*sent = nil
	if err := MoveSlot(dir, id, from, to, ReplaceItem); err == nil || strings.Contains(strings.Join(*sent, "\n"), "replaceitem") {
		t.Fatal(err, *sent)
	}
	// The destination being taken is refused as before.
	extra = ""
	target = slot(1, 1, "")
	*sent = nil
	if err := MoveSlot(dir, id, from, to, ItemReplace); err == nil || strings.Contains(strings.Join(*sent, "\n"), "replace") {
		t.Fatalf("move into a taken slot was allowed: %v %v", err, *sent)
	}
}

func TestCollectLiveOld(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	slot := func(s, n string) string {
		return `Alex has the following entity data: {Slot: ` + s + `b, id: "minecraft:dirt", Count: ` + n + `b}`
	}
	all := map[string]string{"0": slot("0", "10"), "1": slot("1", "64"), "2": slot("2", "30")}
	dir, sent := fakeRCON(t, func(cmd string) string {
		switch {
		case cmd == "list uuids":
			return "There are 1 of a max of 20 players online: Alex (" + id + ")"
		case strings.HasSuffix(cmd, " Inventory"):
			return `Alex has the following entity data: [{Slot: 0b, id: "minecraft:dirt", Count: 10b}, {Slot: 1b, id: "minecraft:dirt", Count: 64b}, {Slot: 2b, id: "minecraft:dirt", Count: 30b}]`
		case strings.HasSuffix(cmd, " EnderItems"):
			return "Alex has the following entity data: []"
		case strings.HasPrefix(cmd, "replaceitem entity Alex hotbar.0 minecraft:dirt "):
			all["0"] = slot("0", cmd[strings.LastIndex(cmd, " ")+1:])
		case strings.HasPrefix(cmd, "data get"):
			for k, v := range all {
				if strings.HasSuffix(cmd, "Inventory[{Slot:"+k+"b}]") {
					return v
				}
			}
			return "Found no elements matching Inventory"
		}
		return "Replaced a slot"
	})
	if err := CollectLive(dir, id, Loc{Path: []int{0}}, ReplaceItem); err != nil {
		t.Fatal(err, *sent)
	}
	var got []string
	for _, c := range *sent {
		if strings.HasPrefix(c, "replaceitem ") {
			got = append(got, strings.TrimPrefix(c, "replaceitem entity Alex "))
		}
	}
	want := []string{"hotbar.0 minecraft:dirt 40", "hotbar.2 minecraft:air 1",
		"hotbar.0 minecraft:dirt 64", "hotbar.1 minecraft:dirt 40"}
	if !slices.Equal(got, want) {
		t.Fatal(got, *sent)
	}
	*sent = nil
	if err := CollectLive(dir, id, Loc{Path: []int{0}}, ReplaceItemSlot); err == nil || len(*sent) != 0 {
		t.Fatalf("1.12 collect was not refused: %v %v", err, *sent)
	}
}

func TestCube(t *testing.T) {
	var pic []byte
	{
		set := &TextureSet{files: map[string][]byte{}}
		pic = testPNG(t)
		set.files["gems:block/ruby"] = pic
		if _, ok := set.Cube("gems", "ruby"); !ok {
			t.Fatal("no cube")
		}
		set.files["gems:item/ruby"] = pic
		if _, ok := set.Cube("gems", "ruby"); ok {
			t.Fatal("an item picture must stay flat")
		}
	}
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
