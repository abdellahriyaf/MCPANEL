package mc

import (
	"slices"
	"strings"
	"testing"
)

func TestCollectLive(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	slot := func(s, n, extra string) string {
		return `{count: ` + n + `, Slot: ` + s + `b, id: "minecraft:dirt"` + extra + `}`
	}
	all := map[string]string{"0": slot("0", "10", ""), "1": slot("1", "64", ""), "2": slot("2", "30", ""),
		"3": slot("3", "5", `, components: {"minecraft:custom_name": "x"}`)}
	dir, sent := fakeRCON(t, func(cmd string) string {
		switch {
		case cmd == "list uuids":
			return "There are 1 of a max of 20 players online: Alex (" + id + ")"
		case strings.HasSuffix(cmd, " Inventory"):
			return "Alex has the following entity data: [" + all["0"] + ", " + all["1"] + ", " + all["2"] + ", " + all["3"] + "]"
		case strings.HasSuffix(cmd, " EnderItems"):
			return "Alex has the following entity data: []"
		case strings.HasPrefix(cmd, "item replace entity Alex hotbar.0 with minecraft:dirt "):
			all["0"] = slot("0", cmd[strings.LastIndex(cmd, " ")+1:], "")
		case strings.HasPrefix(cmd, "data get"):
			for k, v := range all {
				if strings.HasSuffix(cmd, "Inventory[{Slot:"+k+"b}]") {
					return "Alex has the following entity data: " + v
				}
			}
			return "Found no elements matching Inventory"
		}
		return "Replaced a slot"
	})
	if err := CollectLive(dir, id, Loc{Path: []int{0}}, ItemReplace); err != nil {
		t.Fatal(err, *sent)
	}
	var got []string
	for _, c := range *sent {
		if strings.HasPrefix(c, "item ") {
			got = append(got, strings.TrimPrefix(c, "item replace entity Alex "))
		}
	}
	want := []string{"hotbar.0 with minecraft:dirt 40", "hotbar.2 with minecraft:air",
		"hotbar.0 with minecraft:dirt 64", "hotbar.1 with minecraft:dirt 40"}
	if !slices.Equal(got, want) {
		t.Fatal(got, *sent)
	}
}
