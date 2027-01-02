package mc

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const dupeID = "00000000-0000-4000-8000-000000000001"

var (
	dupeRead = regexp.MustCompile(`Inventory\[\{Slot:(-?\d+)b\}\]$`)
	dupeSet  = regexp.MustCompile(`^(?:item replace|replaceitem) entity Alex (\S+) (?:with )?(minecraft:\w+)(?: (\d+))?$`)
	dupeCopy = regexp.MustCompile(`^item replace entity Alex (\S+) from entity Alex (\S+)$`)
)

// dupeServer keeps a dirt-only inventory that changes with every command, so a
// test can act as the player between two of the panel's commands.
func dupeServer(t *testing.T, inv map[int]int, player func(cmd string, inv map[int]int)) string {
	slot := func(name string) int {
		for i := 0; i < 36; i++ {
			if slotName(i, false) == name {
				return i
			}
		}
		t.Errorf("unknown slot %q", name)
		return -1
	}
	item := func(i int) string {
		return `{Slot: ` + strconv.Itoa(i) + `b, id: "minecraft:dirt", Count: ` + strconv.Itoa(inv[i]) + `b}`
	}
	dir, _ := fakeRCON(t, func(cmd string) string {
		reply := "Replaced a slot"
		switch {
		case cmd == "list uuids":
			reply = "There are 1 of a max of 20 players online: Alex (" + dupeID + ")"
		case strings.HasSuffix(cmd, " Inventory"):
			var all []string
			for i := 0; i < 36; i++ {
				if inv[i] > 0 {
					all = append(all, item(i))
				}
			}
			reply = "Alex has the following entity data: [" + strings.Join(all, ", ") + "]"
		case dupeRead.MatchString(cmd):
			i, _ := strconv.Atoi(dupeRead.FindStringSubmatch(cmd)[1])
			reply = "Found no elements matching Inventory"
			if inv[i] > 0 {
				reply = "Alex has the following entity data: " + item(i)
			}
		case strings.HasPrefix(cmd, "data get"):
			reply = "Found no elements matching it"
		case dupeCopy.MatchString(cmd):
			m := dupeCopy.FindStringSubmatch(cmd)
			inv[slot(m[1])] = inv[slot(m[2])]
		case dupeSet.MatchString(cmd):
			m := dupeSet.FindStringSubmatch(cmd)
			n, _ := strconv.Atoi(m[3])
			if m[2] == "minecraft:air" {
				n = 0
			}
			inv[slot(m[1])] = n
		}
		if player != nil {
			player(cmd, inv)
		}
		return reply
	})
	return dir
}

func dupeTotal(inv map[int]int) (n int) {
	for _, c := range inv {
		n += c
	}
	return n
}

// The player moves the first stack (slot 0) to slot 30 right after the panel
// has written its first copy. No item may be gained or lost.
func TestPlayerMovingDuringEditNeverDuplicates(t *testing.T) {
	at := func(s int) Loc { return Loc{Path: []int{s}} }
	ops := map[string]func(dir string, how OldCommand) error{
		"move": func(dir string, how OldCommand) error { return MoveSlot(dir, dupeID, at(0), at(1), how) },
		"split": func(dir string, how OldCommand) error {
			return SpreadLive(dir, dupeID, at(0), []Loc{at(1), at(2)}, 5, how)
		},
		"collect": func(dir string, how OldCommand) error { return CollectLive(dir, dupeID, at(3), how) },
	}
	for name, op := range ops {
		for _, how := range []OldCommand{ItemReplace, ReplaceItem} {
			inv := map[int]int{0: 40}
			if name == "collect" {
				inv[3] = 10
			}
			want, done := dupeTotal(inv), false
			dir := dupeServer(t, inv, func(cmd string, inv map[int]int) {
				if !done && (strings.HasPrefix(cmd, "item replace") || strings.HasPrefix(cmd, "replaceitem")) {
					done = true
					inv[30], inv[0] = inv[0], 0
				}
			})
			if err := op(dir, how); err == nil {
				t.Errorf("%s/%d: no reason was given", name, how)
			}
			if got := dupeTotal(inv); got != want || !done {
				t.Errorf("%s/%d: %d items, want %d: %v", name, how, got, want, inv)
			}
		}
	}
}

func TestUndisturbedEditsStillWork(t *testing.T) {
	at := func(s int) Loc { return Loc{Path: []int{s}} }
	for _, how := range []OldCommand{ItemReplace, ReplaceItem} {
		inv := map[int]int{0: 40, 3: 10}
		dir := dupeServer(t, inv, nil)
		if err := MoveSlot(dir, dupeID, at(0), at(1), how); err != nil || inv[0] != 0 || inv[1] != 40 {
			t.Fatal("move", err, inv)
		}
		if err := SpreadLive(dir, dupeID, at(1), []Loc{at(2)}, 5, how); err != nil || inv[1] != 35 || inv[2] != 5 {
			t.Fatal("split", err, inv)
		}
		if err := CollectLive(dir, dupeID, at(3), how); err != nil || dupeTotal(inv) != 50 || inv[3] != 50 {
			t.Fatal("collect", err, inv)
		}
	}
}
