package mc

import (
	"regexp"
	"strconv"
)

var clockRe = regexp.MustCompile(`time is (\d+)`)

// GameTime reads the game clock over RCON. The command is vanilla, so it works on
// every version and loader.
func GameTime(dir string) (int64, bool) {
	c, ok := dial(dir)
	if !ok {
		return 0, false
	}
	defer c.Close()
	_, out, err := rconSend(c, 2, 2, "time query gametime")
	m := clockRe.FindStringSubmatch(out)
	if err != nil || m == nil {
		return 0, false
	}
	v, err := strconv.ParseInt(m[1], 10, 64)
	return v, err == nil
}
