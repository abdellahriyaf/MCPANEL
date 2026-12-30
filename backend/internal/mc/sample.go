package mc

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
)

type nb struct{ bytes.Buffer }

func (n *nb) s(v string)              { binary.Write(n, binary.BigEndian, uint16(len(v))); n.WriteString(v) }
func (n *nb) tag(t byte, name string) { n.WriteByte(t); n.s(name) }

// SamplePlayerNBT builds a small simulated player file for the -dev fixture.
func SamplePlayerNBT() []byte {
	var n nb
	n.tag(10, "")
	n.tag(5, "Health")
	binary.Write(&n, binary.BigEndian, float32(18.5))
	n.tag(3, "foodLevel")
	binary.Write(&n, binary.BigEndian, int32(17))
	n.tag(3, "XpLevel")
	binary.Write(&n, binary.BigEndian, int32(30))
	n.tag(9, "Inventory")
	n.WriteByte(10)
	binary.Write(&n, binary.BigEndian, int32(2))
	n.tag(1, "Slot")
	n.WriteByte(0)
	n.tag(8, "id")
	n.s("minecraft:diamond_sword")
	n.tag(3, "count")
	binary.Write(&n, binary.BigEndian, int32(1))
	n.WriteByte(0)
	n.tag(1, "Slot")
	n.WriteByte(3) // old style Count byte
	n.tag(8, "id")
	n.s("minecraft:bread")
	n.tag(1, "Count")
	n.WriteByte(12)
	n.WriteByte(0)
	n.tag(9, "EnderItems")
	n.WriteByte(10)
	binary.Write(&n, binary.BigEndian, int32(1))
	n.tag(1, "Slot")
	n.WriteByte(5)
	n.tag(8, "id")
	n.s("minecraft:elytra")
	n.tag(1, "Count")
	n.WriteByte(1)
	n.WriteByte(0)
	n.tag(7, "Junk")
	binary.Write(&n, binary.BigEndian, int32(3))
	n.Write([]byte{1, 2, 3})
	n.WriteByte(0)
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	gz.Write(n.Bytes())
	gz.Close()
	return out.Bytes()
}
