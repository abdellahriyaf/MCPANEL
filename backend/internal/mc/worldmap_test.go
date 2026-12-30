package mc

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"image/color"
	"os"
	"path/filepath"
	"testing"
)

// Small NBT writers for a synthetic chunk.
func nbtTag(t byte, name string, body []byte) []byte {
	return append(append([]byte{t, 0, byte(len(name))}, name...), body...)
}
func text(s string) []byte           { return append([]byte{0, byte(len(s))}, s...) }
func compound(tags ...[]byte) []byte { return append(bytes.Join(tags, nil), 0) }
func compounds(items ...[]byte) []byte {
	b := binary.BigEndian.AppendUint32([]byte{10}, uint32(len(items)))
	return append(b, bytes.Join(items, nil)...)
}

func wrapRegion(root []byte) []byte {
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	w.Write(root)
	w.Close()
	file := make([]byte, 8192+4096)
	binary.BigEndian.PutUint32(file, 2<<8|1) // chunk 0,0 at sector 2
	binary.BigEndian.PutUint32(file[8192:], uint32(z.Len()+1))
	file[8196] = 2
	copy(file[8197:], z.Bytes())
	return file
}

func nbtLongs(name string, vals []int64) []byte {
	body := binary.BigEndian.AppendUint32(nil, uint32(len(vals)))
	for _, v := range vals {
		body = binary.BigEndian.AppendUint64(body, uint64(v))
	}
	return nbtTag(12, name, body)
}

func nbtBytes(name string, vals []byte) []byte {
	body := binary.BigEndian.AppendUint32(nil, uint32(len(vals)))
	return nbtTag(7, name, append(body, vals...))
}

func nbtStrings(name string, vals ...string) []byte {
	body := binary.BigEndian.AppendUint32([]byte{8}, uint32(len(vals)))
	for _, v := range vals {
		body = append(body, text(v)...)
	}
	return nbtTag(9, name, body)
}

func nbtInts(name string, vals []int32) []byte {
	body := binary.BigEndian.AppendUint32(nil, uint32(len(vals)))
	for _, v := range vals {
		body = binary.BigEndian.AppendUint32(body, uint32(v))
	}
	return nbtTag(11, name, body)
}

// preFlatteningRegion is a 1.12 chunk: numeric Blocks/Data nibbles, no Status.
// The top section is air over stone with water at 3 and 12 and red wool at 5.
func preFlatteningRegion() []byte {
	stone := make([]byte, 4096)
	for i := range stone {
		stone[i] = 1
	}
	top := make([]byte, 4096)
	top[3], top[12], top[5] = 9, 9, 35
	data := make([]byte, 2048)
	data[2] = 14 << 4 // block 5 is odd: red wool (data 14)
	secs := []any{
		compound(nbtTag(1, "Y", []byte{0}), nbtBytes("Blocks", stone)),
		compound(nbtTag(1, "Y", []byte{1}), nbtBytes("Blocks", top), nbtBytes("Data", data)),
	}
	list := binary.BigEndian.AppendUint32([]byte{10}, uint32(len(secs)))
	for _, s := range secs {
		list = append(list, s.([]byte)...)
	}
	level := compound(nbtTag(9, "Sections", list))
	root := nbtTag(10, "", compound(nbtTag(10, "Level", level), nbtTag(3, "DataVersion", binary.BigEndian.AppendUint32(nil, 1343))))
	return wrapRegion(root)
}

func TestRegionImageBefore113(t *testing.T) {
	img, skipped, err := RegionImage(context.Background(), bytes.NewReader(preFlatteningRegion()))
	if err != nil || skipped != 0 {
		t.Fatal(err, skipped)
	}
	if got := img.NRGBAAt(3, 0); got != blockColor("minecraft:water") {
		t.Errorf("water at 3: %v", got)
	}
	if got := img.NRGBAAt(12, 0); got != blockColor("minecraft:water") {
		t.Errorf("water at 12: %v", got)
	}
	if got := img.NRGBAAt(5, 0); got != blockColor("minecraft:red_wool") {
		t.Errorf("red wool from Data nibble: %v", got)
	}
	if got := img.NRGBAAt(0, 0); got != blockColor("minecraft:stone") {
		t.Errorf("air over stone: %v", got)
	}
}

func TestDrawBiomes(t *testing.T) {
	// 1.18+: one section with a plains/desert palette; cell (x=1, z=0, top y) is desert.
	sec := compound(nbtTag(1, "Y", []byte{4}), nbtTag(10, "biomes", compound(
		nbtStrings("palette", "minecraft:plains", "minecraft:desert"),
		nbtLongs("data", []int64{1 << 49}))))
	chunk := nbtTag(10, "", compound(nbtTag(8, "Status", text("minecraft:full")), nbtTag(9, "sections", compounds(sec))))
	img, skipped, err := DrawBiomes(context.Background(), bytes.NewReader(wrapRegion(chunk)), nil)
	if err != nil || skipped != 0 {
		t.Fatal(err, skipped)
	}
	if got := img.NRGBAAt(0, 0); got != biomeColor("minecraft:plains") {
		t.Errorf("plains: %v", got)
	}
	if got := img.NRGBAAt(4, 0); got != biomeColor("minecraft:desert") {
		t.Errorf("desert: %v", got)
	}
	if img.NRGBAAt(16, 0).A != 0 {
		t.Error("missing chunk must stay blank")
	}

	// 1.15-1.17: Level.Biomes int array, 4x4 cells; cell (x=1, z=0) at the top is desert.
	biomes := make([]int32, 1024)
	for i := range biomes {
		biomes[i] = 1
	}
	biomes[63*16+1] = 2
	level := compound(nbtTag(8, "Status", text("full")), nbtInts("Biomes", biomes))
	root := nbtTag(10, "", compound(nbtTag(10, "Level", level), nbtTag(3, "DataVersion", binary.BigEndian.AppendUint32(nil, 2230))))
	img, skipped, err = DrawBiomes(context.Background(), bytes.NewReader(wrapRegion(root)), nil)
	if err != nil || skipped != 0 {
		t.Fatal(err, skipped)
	}
	if got := img.NRGBAAt(4, 0); got != biomeColor("minecraft:desert") {
		t.Errorf("1.15 biome: %v", got)
	}
	if got := img.NRGBAAt(0, 0); got != biomeColor("minecraft:plains") {
		t.Errorf("1.15 plains: %v", got)
	}

	// Pre-1.13: 2D byte array with old numeric ids; column (1, 0) is desert.
	old := make([]byte, 256)
	for i := range old {
		old[i] = 1
	}
	old[1] = 2
	level = compound(nbtBytes("Biomes", old))
	root = nbtTag(10, "", compound(nbtTag(10, "Level", level), nbtTag(3, "DataVersion", binary.BigEndian.AppendUint32(nil, 1343))))
	img, skipped, err = DrawBiomes(context.Background(), bytes.NewReader(wrapRegion(root)), nil)
	if err != nil || skipped != 0 {
		t.Fatal(err, skipped)
	}
	if got := img.NRGBAAt(1, 0); got != biomeColor("minecraft:desert") {
		t.Errorf("pre-1.13 biome: %v", got)
	}
	if got := img.NRGBAAt(0, 0); got != biomeColor("minecraft:plains") {
		t.Errorf("pre-1.13 plains: %v", got)
	}
}

func testRegion(status string) []byte {
	// Section 0 is all stone. Section 1 is air except water at x=1, z=0, y=0.
	stone := compound(nbtTag(1, "Y", []byte{0}), nbtTag(10, "block_states", compound(
		nbtTag(9, "palette", compounds(compound(nbtTag(8, "Name", text("minecraft:stone"))))))))
	data := binary.BigEndian.AppendUint32(nil, 256)
	data = binary.BigEndian.AppendUint64(data, 1<<4)
	data = append(data, make([]byte, 255*8)...)
	top := compound(nbtTag(1, "Y", []byte{1}), nbtTag(10, "block_states", compound(
		nbtTag(9, "palette", compounds(compound(nbtTag(8, "Name", text("minecraft:air"))), compound(nbtTag(8, "Name", text("minecraft:water"))))),
		nbtTag(12, "data", data))))
	root := nbtTag(10, "", compound(nbtTag(8, "Status", text(status)), nbtTag(9, "sections", compounds(stone, top))))
	return wrapRegion(root)
}

// legacyRegion is a 1.13-1.15 chunk: Level.Sections with Palette and BlockStates
// packed across long boundaries. Palette indexes 3 and 12 are water (12 spans
// longs 0 and 1); the rest of the top section is air over stone.
func legacyRegion(version int32, status string) []byte {
	stone := compound(nbtTag(1, "Y", []byte{0}), nbtTag(9, "Palette", compounds(compound(nbtTag(8, "Name", text("minecraft:stone"))))))
	items := make([][]byte, 17)
	for i := range items {
		name := "minecraft:stone"
		if i == 0 {
			name = "minecraft:air"
		} else if i == 16 {
			name = "minecraft:water"
		}
		items[i] = compound(nbtTag(8, "Name", text(name)))
	}
	data := make([]int64, (4096*5+63)/64)
	set := func(i, v int) {
		bit := i * 5
		data[bit/64] |= int64(v) << (bit % 64)
		if bit%64+5 > 64 {
			data[bit/64+1] |= int64(v) >> (64 - bit%64)
		}
	}
	set(3, 16)
	set(12, 16)
	top := compound(nbtTag(1, "Y", []byte{1}), nbtTag(9, "Palette", compounds(items...)), nbtLongs("BlockStates", data))
	level := compound(nbtTag(8, "Status", text(status)), nbtTag(9, "Sections", compounds(stone, top)))
	root := nbtTag(10, "", compound(nbtTag(10, "Level", level), nbtTag(3, "DataVersion", binary.BigEndian.AppendUint32(nil, uint32(version)))))
	return wrapRegion(root)
}

func TestRegionImageBefore116(t *testing.T) {
	for _, status := range []string{"minecraft:full", "minecraft:postprocessed"} {
		img, skipped, err := RegionImage(context.Background(), bytes.NewReader(legacyRegion(2230, status)))
		if err != nil || skipped != 0 {
			t.Fatal(status, err, skipped)
		}
		water, stone := blockColor("minecraft:water"), blockColor("minecraft:stone")
		if got := img.NRGBAAt(3, 0); got != water {
			t.Errorf("%s: block in one long: %v", status, got)
		}
		if got := img.NRGBAAt(12, 0); got != water {
			t.Errorf("%s: block across two longs: %v", status, got)
		}
		if got := img.NRGBAAt(0, 0); got != stone {
			t.Errorf("%s: air over stone: %v", status, got)
		}
	}
}

// 1.13-1.15 sections without a Palette list store global block state ids.
// The same id maps to different blocks in 1.13 and 1.14+, so the chunk's
// DataVersion picks the table. Top section: air except water at 3 and 12 and
// red wool at 5, over stone.
func TestRegionImageGlobalPalette(t *testing.T) {
	pack := func(fill, override int64) []int64 {
		data := make([]int64, (4096*14+63)/64)
		for i := 0; i < 4096; i++ {
			v := fill
			switch i {
			case 3, 12:
				v = 34 // water
			case 5:
				v = override
			}
			bit := i * 14
			data[bit/64] |= v << (bit % 64)
			if bit%64+14 > 64 {
				data[bit/64+1] |= v >> (64 - bit%64)
			}
		}
		return data
	}
	for _, tc := range []struct {
		version int32
		red     int64
	}{
		{1631, 1097}, // 1.13.2, DataVersion 1631
		{1976, 1397}, // 1.14.4, DataVersion 1976
		{2230, 1397}, // 1.15.2, DataVersion 2230
	} {
		stone := compound(nbtTag(1, "Y", []byte{0}), nbtLongs("BlockStates", pack(1, 0)))
		top := compound(nbtTag(1, "Y", []byte{1}), nbtLongs("BlockStates", pack(0, tc.red)))
		level := compound(nbtTag(8, "Status", text("full")), nbtTag(9, "Sections", compounds(stone, top)))
		root := nbtTag(10, "", compound(nbtTag(10, "Level", level), nbtTag(3, "DataVersion", binary.BigEndian.AppendUint32(nil, uint32(tc.version)))))
		img, skipped, err := RegionImage(context.Background(), bytes.NewReader(wrapRegion(root)))
		if err != nil || skipped != 0 {
			t.Fatal(tc.version, err, skipped)
		}
		water, stoneCol, red := blockColor("minecraft:water"), blockColor("minecraft:stone"), blockColor("minecraft:red_wool")
		if got := img.NRGBAAt(3, 0); got != water {
			t.Errorf("%d: water at 3: %v", tc.version, got)
		}
		if got := img.NRGBAAt(12, 0); got != water {
			t.Errorf("%d: water at 12: %v", tc.version, got)
		}
		if got := img.NRGBAAt(5, 0); got != red {
			t.Errorf("%d: red wool: %v", tc.version, got)
		}
		if got := img.NRGBAAt(0, 0); got != stoneCol {
			t.Errorf("%d: air over stone: %v", tc.version, got)
		}
	}
	// Without a known DataVersion the section is skipped rather than guessed.
	section := compound(nbtTag(1, "Y", []byte{0}), nbtLongs("BlockStates", []int64{0}))
	level := compound(nbtTag(8, "Status", text("full")), nbtTag(9, "Sections", compounds(section)))
	unknown := nbtTag(10, "", compound(nbtTag(10, "Level", level)))
	if _, skipped, err := RegionImage(context.Background(), bytes.NewReader(wrapRegion(unknown))); err != nil || skipped != 1 {
		t.Fatal("unknown global palette", err, skipped)
	}
}

func TestRegionImage(t *testing.T) {
	img, skipped, err := RegionImage(context.Background(), bytes.NewReader(testRegion("minecraft:full")))
	if err != nil || skipped != 0 {
		t.Fatal(err, skipped)
	}
	if got := img.NRGBAAt(1, 0); got != blockColor("minecraft:water") {
		t.Errorf("top block: %v", got)
	}
	if got := img.NRGBAAt(0, 0); got != blockColor("minecraft:stone") {
		t.Errorf("block under air: %v", got)
	}
	if img.NRGBAAt(16, 0).A != 0 {
		t.Error("missing chunk must stay blank")
	}
	img, _, _ = RegionImage(context.Background(), bytes.NewReader(testRegion("minecraft:noise")))
	if img.NRGBAAt(0, 0).A != 0 {
		t.Error("unfinished chunk must stay blank")
	}
}

func TestRegionImageDamagedChunk(t *testing.T) {
	b := testRegion("minecraft:full")
	b[8197] ^= 0xff
	if _, skipped, err := RegionImage(context.Background(), bytes.NewReader(b)); err != nil || skipped != 1 {
		t.Fatal(err, skipped)
	}
}

func TestListRegions(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "server.properties"), []byte("level-name=new\n"), 0o600)
	if w, r, err := ListRegions(d); err != nil || w != "new" || len(r) != 0 {
		t.Fatal(w, r, err)
	}
	os.MkdirAll(filepath.Join(d, "new/region"), 0o700)
	os.WriteFile(filepath.Join(d, "new/region/r.-1.2.mca"), testRegion("minecraft:full"), 0o600)
	os.WriteFile(filepath.Join(d, "new/region/r.0.0.mca"), nil, 0o600)
	_, r, err := ListRegions(d)
	if err != nil || len(r) != 1 || r[0].X != -1 || r[0].Z != 2 {
		t.Fatal(r, err)
	}
	os.WriteFile(filepath.Join(d, "server.properties"), []byte("level-name=../..\n"), 0o600)
	if _, _, err := ListRegions(d); err == nil {
		t.Fatal("path escape allowed")
	}
}

func TestLevelImage(t *testing.T) {
	at := func(level, x int) color.NRGBA {
		img, skipped, err := LevelImage(context.Background(), bytes.NewReader(testRegion("minecraft:full")), level)
		if err != nil || skipped != 0 {
			t.Fatal(err, skipped)
		}
		return img.NRGBAAt(x, 0)
	}
	stone, water := blockColor("minecraft:stone"), blockColor("minecraft:water")
	if got := at(16, 1); got != water {
		t.Errorf("block on the level: %v", got)
	}
	if got := at(15, 1); got != stone {
		t.Errorf("blocks above the level must be cut away: %v", got)
	}
	if got := at(20, 1); got != darker(water, 4) {
		t.Errorf("block below the level: %v", got)
	}
	if got := at(-1, 0); got.A != 0 {
		t.Errorf("nothing at or below the level: %v", got)
	}
}
