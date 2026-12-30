package mc

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Live player positions over vanilla RCON (localhost only). Only fixed read commands are sent.
type LivePos struct {
	UUID      string  `json:"uuid"`
	Name      string  `json:"name"`
	Dimension string  `json:"dimension"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Z         float64 `json:"z"`
	Health    float64 `json:"health"`
	Food      int     `json:"food"`
	XPLevel   int     `json:"xpLevel"`
}

var (
	listRe = regexp.MustCompile(`([A-Za-z0-9_]{1,16}) \(([0-9a-f-]{36})\)`)
	posRe  = regexp.MustCompile(`\[(-?[0-9.]+)d, (-?[0-9.]+)d, (-?[0-9.]+)d\]`)
	dimRe  = regexp.MustCompile(`"([a-z0-9_.-]+:[a-z0-9_./-]+)"`)
)

func rconSend(c net.Conn, id, kind int32, body string) (int32, string, error) {
	b := make([]byte, 14+len(body))
	binary.LittleEndian.PutUint32(b, uint32(10+len(body)))
	binary.LittleEndian.PutUint32(b[4:], uint32(id))
	binary.LittleEndian.PutUint32(b[8:], uint32(kind))
	copy(b[12:], body)
	if _, err := c.Write(b); err != nil {
		return 0, "", err
	}
	var n int32
	if err := binary.Read(c, binary.LittleEndian, &n); err != nil {
		return 0, "", err
	}
	if n < 10 || n > 8192 {
		return 0, "", errors.New("bad rcon reply")
	}
	r := make([]byte, n)
	if _, err := io.ReadFull(c, r); err != nil {
		return 0, "", err
	}
	got := int32(binary.LittleEndian.Uint32(r))
	out := append([]byte{}, r[8:n-2]...)
	for last := len(out); last >= 4096 && len(out) < 1<<20; {
		var m int32
		if err := binary.Read(c, binary.LittleEndian, &m); err != nil || m < 10 || m > 8192 {
			return 0, "", errors.New("bad rcon reply")
		}
		p := make([]byte, m)
		if _, err := io.ReadFull(c, p); err != nil {
			return 0, "", err
		}
		out, last = append(out, p[8:m-2]...), int(m-10)
	}
	return got, string(out), nil
}

func dial(dir string) (net.Conn, bool) {
	p, err := ReadProperties(dir)
	if err != nil || p["enable-rcon"] != "true" || p["rcon.password"] == "" {
		return nil, false
	}
	port := p["rcon.port"]
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		port = "25575"
	}
	return borrowRCON(net.JoinHostPort("127.0.0.1", port), p["rcon.password"])
}

// LivePositions returns ok=false when RCON is off or unreachable.
func LivePositions(dir string) ([]LivePos, bool) {
	c, ok := dial(dir)
	if !ok {
		return nil, false
	}
	defer c.Close()
	_, list, err := rconSend(c, 2, 2, "list uuids")
	if err != nil {
		return nil, false
	}
	out := []LivePos{}
	saved := false
	for _, m := range listRe.FindAllStringSubmatch(list, 50) {
		_, pos, e1 := rconSend(c, 3, 2, "data get entity "+m[1]+" Pos")
		if e1 == nil && strings.HasPrefix(pos, "Unknown") {
			// No "data get" before 1.13: ask for a save and read the player file instead.
			if !saved {
				saveForLive(c, dir)
				saved = true
			}
			if l, ok := savedPos(dir, m[2]); ok {
				l.Name = m[1]
				out = append(out, l)
			}
			continue
		}
		_, dim, e2 := rconSend(c, 4, 2, "data get entity "+m[1]+" Dimension")
		v := posRe.FindStringSubmatch(pos)
		d := parseDimension(dim)
		if e1 != nil || e2 != nil || v == nil || d == "" {
			continue
		}
		l := LivePos{UUID: m[2], Name: m[1], Dimension: d}
		l.X, _ = strconv.ParseFloat(v[1], 64)
		l.Y, _ = strconv.ParseFloat(v[2], 64)
		l.Z, _ = strconv.ParseFloat(v[3], 64)
		num := func(key string) float64 {
			_, reply, err := rconSend(c, 5, 2, "data get entity "+m[1]+" "+key)
			_, v, _ := strings.Cut(reply, "entity data: ")
			if err != nil {
				return 0
			}
			n, _ := strconv.ParseFloat(strings.TrimRight(v, "bsLfd"), 64)
			return n
		}
		l.Health, l.Food, l.XPLevel = num("Health"), int(num("foodLevel")), int(num("XpLevel"))
		out = append(out, l)
	}
	return out, true
}

// LiveInventory reads an online player's items from the running server; ok=false means use the saved file.
func LiveInventory(dir, uuid string) (*Inventory, bool) {
	c, ok := dial(dir)
	if !ok {
		return nil, false
	}
	defer c.Close()
	_, list, err := rconSend(c, 2, 2, "list uuids")
	if err != nil {
		return nil, false
	}
	name := ""
	for _, m := range listRe.FindAllStringSubmatch(list, -1) {
		if m[2] == uuid {
			name = m[1]
		}
	}
	if name == "" {
		return nil, false
	}
	// ask reads one value; an empty string means the server did not return it
	ask := func(key string) string {
		_, r, err := rconSend(c, 3, 2, "data get entity "+name+" "+key)
		_, v, found := strings.Cut(r, "entity data: ")
		if err != nil || !found {
			return ""
		}
		return v
	}
	num := func(key string) float64 {
		n, _ := strconv.ParseFloat(strings.TrimRight(ask(key), "bsLfd"), 64)
		return n
	}
	inv := ask("Inventory")
	if inv == "" {
		return nil, false
	}
	worn := withWorn(snbtItems(inv), parseSNBT(ask("equipment")))
	return &Inventory{Items: worn, EnderChest: snbtItems(ask("EnderItems")),
		Health: num("Health"), Food: int(num("foodLevel")), XPLevel: int(num("XpLevel")),
		GameMode: int(num("playerGameType")), Saved: time.Now().UTC().Format("2006-01-02T15:04:05Z")}, true
}

// snbtItems reads an item list as printed by the server.
func snbtItems(s string) []Item { return items(parseSNBT(s)) }

var msptRe = regexp.MustCompile(`Average time per tick: ([0-9.]+) ?ms`)
var targetRe = regexp.MustCompile(`Target tick rate: ([0-9.]+)`)

// ParseTPS reads the reply of "tick query".
func ParseTPS(s string) (float64, bool) {
	m := msptRe.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	ms, err := strconv.ParseFloat(m[1], 64)
	if err != nil || ms <= 0 {
		return 0, false
	}
	target := 20.0
	if t := targetRe.FindStringSubmatch(s); t != nil {
		if v, err := strconv.ParseFloat(t[1], 64); err == nil && v > 0 {
			target = v
		}
	}
	return min(target, 1000/ms), true
}

// TPS asks a running server over RCON; ok=false when that is not possible.
func TPS(dir string) (float64, bool) {
	c, ok := dial(dir)
	if !ok {
		return 0, false
	}
	defer c.Close()
	_, out, err := rconSend(c, 2, 2, "tick query")
	if err != nil {
		return 0, false
	}
	if v, ok := ParseTPS(out); ok {
		return v, true
	}
	// Before 1.20.3 only some server types have a TPS command of their own.
	for i, cmd := range []string{"tps", "forge tps", "neoforge tps"} {
		if _, out, err = rconSend(c, 3+int32(i), 2, cmd); err != nil {
			break
		}
		if v, ok := parseLoaderTPS(out); ok {
			return v, true
		}
	}
	return 0, false
}

var (
	colorRe    = regexp.MustCompile(`§.`)
	paperRe    = regexp.MustCompile(`TPS from last [^:]*: *\*?([0-9.]+)`)
	forgeRe    = regexp.MustCompile(`Overall ?: *Mean tick time: *[0-9.]+ ms\. *Mean TPS: *([0-9.]+)`)
	forgeNewRe = regexp.MustCompile(`Overall: *([0-9.]+) TPS`)
)

// parseLoaderTPS reads Paper's "tps" and Forge's or NeoForge's overall line.
func parseLoaderTPS(s string) (float64, bool) {
	s = colorRe.ReplaceAllString(s, "")
	for _, re := range []*regexp.Regexp{paperRe, forgeRe, forgeNewRe} {
		if m := re.FindStringSubmatch(s); m != nil {
			v, err := strconv.ParseFloat(m[1], 64)
			return v, err == nil
		}
	}
	return 0, false
}

var oldDimRe = regexp.MustCompile(`entity data: (-1|0|1)$`)

// parseDimension reads a name (1.16+) or the number used by 1.13 to 1.15.
func parseDimension(s string) string {
	if m := dimRe.FindStringSubmatch(s); m != nil {
		return m[1]
	}
	if m := oldDimRe.FindStringSubmatch(strings.TrimSpace(s)); m != nil {
		return map[string]string{"-1": "minecraft:the_nether", "0": "minecraft:overworld", "1": "minecraft:the_end"}[m[1]]
	}
	return ""
}
