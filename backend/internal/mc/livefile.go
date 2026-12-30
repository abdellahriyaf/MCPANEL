package mc

import (
	"net"
	"os"
	"sync"
	"time"
)

// Saving costs server time, so it is asked for at most this often per server,
// and only while someone is looking at live data.
const liveSaveEvery = 10 * time.Second

var liveSaved sync.Map // server folder -> time.Time

func saveForLive(c net.Conn, dir string) {
	if t, ok := liveSaved.Load(dir); ok && time.Since(t.(time.Time)) < liveSaveEvery {
		return
	}
	liveSaved.Store(dir, time.Now())
	_, _, _ = rconSend(c, 6, 2, "save-all")
}

// savedPos reads position and state from the player file.
func savedPos(dir, uuid string) (LivePos, bool) {
	if !UUIDRe.MatchString(uuid) {
		return LivePos{}, false
	}
	level := "world"
	if p, err := ReadProperties(dir); err == nil && p["level-name"] != "" {
		level = p["level-name"]
	}
	f, _, err := openRegular(dir, playerRel(dir, level, uuid), os.O_RDONLY)
	if err != nil {
		return LivePos{}, false
	}
	defer f.Close()
	root, err := ParseNBT(f)
	if err != nil {
		return LivePos{}, false
	}
	pos, _ := root["Pos"].([]any)
	if len(pos) != 3 {
		return LivePos{}, false
	}
	l := LivePos{UUID: uuid}
	l.X, _ = pos[0].(float64)
	l.Y, _ = pos[1].(float64)
	l.Z, _ = pos[2].(float64)
	switch d := root["Dimension"].(type) {
	case string:
		l.Dimension = d
	case int64:
		l.Dimension = map[int64]string{-1: "minecraft:the_nether", 0: "minecraft:overworld", 1: "minecraft:the_end"}[d]
	}
	l.Health, _ = root["Health"].(float64)
	food, _ := root["foodLevel"].(int64)
	xp, _ := root["XpLevel"].(int64)
	l.Food, l.XPLevel = int(food), int(xp)
	return l, true
}
