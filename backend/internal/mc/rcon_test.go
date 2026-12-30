package mc

import (
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLivePositions(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		for {
			var n, id, kind int32
			if binary.Read(c, binary.LittleEndian, &n) != nil {
				return
			}
			binary.Read(c, binary.LittleEndian, &id)
			binary.Read(c, binary.LittleEndian, &kind)
			b := make([]byte, n-8)
			io.ReadFull(c, b)
			q, a := string(b), ""
			if strings.HasPrefix(q, "list") {
				a = "There are 1 of a max of 20 players online: Steve (123e4567-e89b-12d3-a456-426614174000)"
			} else if strings.Contains(q, " Pos") {
				a = "Steve has the following entity data: [1.5d, 64.0d, -2.0d]"
			} else if strings.Contains(q, "Dimension") {
				a = `Steve has the following entity data: "minecraft:overworld"`
			}
			binary.Write(c, binary.LittleEndian, []int32{int32(10 + len(a)), id, 0})
			c.Write(append([]byte(a), 0, 0))
		}
	}()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "server.properties"), []byte("enable-rcon=true\nrcon.password=x\nrcon.port="+port+"\n"), 0o600)
	got, ok := LivePositions(d)
	if !ok || len(got) != 1 || got[0].Z != -2 || got[0].Dimension != "minecraft:overworld" {
		t.Fatal(ok, got)
	}
}

func TestSNBTItems(t *testing.T) {
	got := snbtItems(`[{Slot: 0b, id: "minecraft:dirt", count: 3}, {components: {"minecraft:custom_name": '"a},{b"', x: [{id: "no", Slot: 9b}]}, Count: 2b, Slot: -106b, id: "minecraft:shield"}]`)
	if len(got) != 2 || !reflect.DeepEqual(got[0], Item{Slot: 0, ID: "minecraft:dirt", Count: 3}) || got[1].Slot != -106 || got[1].ID != "minecraft:shield" || got[1].Count != 2 {
		t.Fatal(got)
	}
}

func TestItemTags(t *testing.T) {
	got := snbtItems(`[{Slot: 0b, id: "minecraft:bow", count: 1, components: {"minecraft:custom_name": '"Zap"', "minecraft:enchantments": {levels: {"minecraft:fire_aspect": 2}}, "minecraft:damage": 4}}]`)
	if len(got) != 1 || got[0].Tags != "Named: Zap, fire aspect 2, damage 4" {
		t.Fatal(got)
	}
}

func TestSlotName(t *testing.T) {
	if slotName(9, false) != "inventory.0" || slotName(103, false) != "armor.head" || slotName(27, true) != "" {
		t.Fatal("bad slot mapping")
	}
	if SetSlot(t.TempDir(), "x", 0, false, "stone\nop me", 1, ItemReplace) == nil {
		t.Fatal("accepted injection")
	}
}
