package mc

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"testing"
)

func decode(b []byte, nodes int) error {
	n := &nbtR{r: bytes.NewReader(b), nodes: nodes, longs: true}
	_, err := n.payload(10, 0)
	return err
}

func TestNBTLimits(t *testing.T) {
	// A long array and a list claiming far more than the data holds.
	huge := nbtTag(12, "a", binary.BigEndian.AppendUint32(nil, 1<<31))
	if decode(append(huge, 0), maxDocNodes) == nil {
		t.Fatal("array longer than the data")
	}
	list := nbtTag(9, "l", binary.BigEndian.AppendUint32([]byte{1}, 1<<19))
	if decode(append(list, 0), maxDocNodes) == nil {
		t.Fatal("list longer than the data")
	}
	var many []byte
	for i := 0; i < 100; i++ {
		many = append(many, nbtTag(1, "x", []byte{1})...)
	}
	many = append(many, 0)
	if decode(many, 10) == nil || decode(many, 1000) != nil {
		t.Fatal("value limit")
	}
}

func TestRegionLimits(t *testing.T) {
	ctx := context.Background()
	b := testRegion("minecraft:full")
	// Every header entry points at the same chunk: it is read once.
	for i := 1; i < 1024; i++ {
		copy(b[i*4:i*4+4], b[:4])
	}
	if _, skipped, err := RegionImage(ctx, bytes.NewReader(b)); err != nil || skipped != 1023 {
		t.Fatal(skipped, err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := RegionImage(gone, bytes.NewReader(b)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, limit := range []*int{&maxTileData, &maxTileNodes} {
		old := *limit
		*limit = 10
		_, _, err := RegionImage(ctx, bytes.NewReader(testRegion("minecraft:full")))
		*limit = old
		if !errors.Is(err, ErrTooComplex) {
			t.Fatal(err)
		}
	}
}

func FuzzNBT(f *testing.F) {
	f.Add([]byte{0})
	f.Add(append(nbtTag(9, "l", compounds(compound(nbtTag(8, "n", text("x"))))), 0))
	f.Fuzz(func(t *testing.T, b []byte) { _ = decode(b, 10000) })
}

func FuzzRegion(f *testing.F) {
	f.Add(testRegion("minecraft:full"))
	f.Fuzz(func(t *testing.T, b []byte) { _, _, _ = RegionImage(context.Background(), bytes.NewReader(b)) })
}

func TestDyedColors(t *testing.T) {
	for id, want := range map[string][3]uint8{"minecraft:blue_wool": {51, 76, 178}, "minecraft:light_blue_concrete": {102, 153, 216}, "minecraft:red_glazed_terracotta": {153, 51, 51}} {
		if c := blockColor(id); c.R != want[0] || c.G != want[1] || c.B != want[2] {
			t.Fatal(id, c)
		}
	}
}
