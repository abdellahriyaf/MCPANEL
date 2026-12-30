package mc

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// itemTextKey holds an item's tag as command text, added beside the parsed item.
const itemTextKey = "\x00snbt"

var bareKey = regexp.MustCompile(`^[A-Za-z0-9_.+-]+$`)

// tagText writes a tag the way 1.12 commands read it, with sorted keys so two saves
// of one item compare equal. It reports false for data it cannot write safely.
func tagText(c *tag) (string, bool) {
	num := func(b []byte) int64 {
		var n uint64
		for _, x := range b {
			n = n<<8 | uint64(x)
		}
		shift := 64 - 8*len(b)
		return int64(n<<shift) >> shift
	}
	switch c.t {
	case 1, 2, 3, 4:
		return strconv.FormatInt(num(c.raw), 10) + []string{"", "b", "s", "", "L"}[c.t], true
	case 5:
		return strconv.FormatFloat(float64(math.Float32frombits(binary.BigEndian.Uint32(c.raw))), 'f', -1, 32) + "f", true
	case 6:
		return strconv.FormatFloat(math.Float64frombits(binary.BigEndian.Uint64(c.raw)), 'f', -1, 64) + "d", true
	case 8:
		s := c.str()
		if strings.ContainsAny(s, "\n\r\x00") {
			return "", false
		}
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`, true
	case 7, 11:
		size, head, suffix := 1, "[B;", "b"
		if c.t == 11 {
			size, head, suffix = 4, "[I;", ""
		}
		var out []string
		for i := 4; i+size <= len(c.raw); i += size {
			out = append(out, strconv.FormatInt(num(c.raw[i:i+size]), 10)+suffix)
		}
		return head + strings.Join(out, ",") + "]", true
	case 9:
		var out []string
		for _, v := range c.list {
			s, ok := tagText(v)
			if !ok {
				return "", false
			}
			out = append(out, s)
		}
		return "[" + strings.Join(out, ",") + "]", true
	case 10:
		keys := slices.Clone(c.keys)
		slices.Sort(keys)
		var out []string
		for _, k := range keys {
			s, ok := tagText(c.kids[k])
			if !ok || !bareKey.MatchString(k) {
				return "", false
			}
			out = append(out, k+":"+s)
		}
		return "{" + strings.Join(out, ",") + "}", true
	}
	return "", false
}

// addItemTags notes the command text of every tagged item in the parsed save.
func addItemTags(root map[string]any, packed []byte) {
	gz, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return
	}
	data, err := io.ReadAll(io.LimitReader(gz, 16<<20))
	if err != nil || len(data) < 3 || data[0] != 10 {
		return
	}
	r := bytes.NewReader(data[1:])
	if _, err := decodeTag(r, 8, 0); err != nil {
		return
	}
	typed, err := decodeTag(r, 10, 0)
	if err != nil {
		return
	}
	for _, key := range []string{"Inventory", "EnderItems"} {
		list, _ := root[key].([]any)
		t := typed.get(key)
		if t == nil || len(t.list) != len(list) {
			continue
		}
		for i, item := range t.list {
			if data := item.get("tag"); data != nil {
				if s, ok := tagText(data); ok {
					obj(list[i])[itemTextKey] = s
				}
			}
		}
	}
}
