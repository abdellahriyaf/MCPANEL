package mc

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestSavedPos(t *testing.T) {
	var b bytes.Buffer
	tag := func(kind byte, name string) {
		b.WriteByte(kind)
		binary.Write(&b, binary.BigEndian, uint16(len(name)))
		b.WriteString(name)
	}
	tag(10, "")
	tag(9, "Pos")
	b.WriteByte(6)
	binary.Write(&b, binary.BigEndian, int32(3))
	for _, v := range []float64{1.5, 64, -7} {
		binary.Write(&b, binary.BigEndian, math.Float64bits(v))
	}
	tag(3, "Dimension")
	binary.Write(&b, binary.BigEndian, int32(-1))
	tag(5, "Health")
	binary.Write(&b, binary.BigEndian, math.Float32bits(18))
	tag(3, "foodLevel")
	binary.Write(&b, binary.BigEndian, int32(17))
	tag(3, "XpLevel")
	binary.Write(&b, binary.BigEndian, int32(5))
	b.WriteByte(0)
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	w.Write(b.Bytes())
	w.Close()
	dir, id := t.TempDir(), "11111111-2222-3333-4444-555555555555"
	os.MkdirAll(filepath.Join(dir, "world", "playerdata"), 0o700)
	os.WriteFile(filepath.Join(dir, "world", "playerdata", id+".dat"), z.Bytes(), 0o600)
	l, ok := savedPos(dir, id)
	want := LivePos{UUID: id, Dimension: "minecraft:the_nether", X: 1.5, Y: 64, Z: -7, Health: 18, Food: 17, XPLevel: 5}
	if !ok || l != want {
		t.Fatalf("%v %+v", ok, l)
	}
}
