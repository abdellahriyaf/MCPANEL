package mc

import (
	"strconv"
	"strings"
)

// parseSNBT reads the text form the server prints over RCON into the same shape
// ParseNBT returns. It is tolerant: bad input just ends early.
func parseSNBT(s string) any {
	p := &snbt{s: s}
	return p.value(0)
}

type snbt struct {
	s string
	i int
}

func (p *snbt) skip() {
	for p.i < len(p.s) && strings.IndexByte(" \n\t,", p.s[p.i]) >= 0 {
		p.i++
	}
}

func (p *snbt) token() (string, bool) {
	p.skip()
	if p.i >= len(p.s) {
		return "", false
	}
	if q := p.s[p.i]; q == '"' || q == '\'' {
		var b strings.Builder
		for p.i++; p.i < len(p.s) && p.s[p.i] != q; p.i++ {
			if p.s[p.i] == '\\' && p.i+1 < len(p.s) {
				p.i++
			}
			b.WriteByte(p.s[p.i])
		}
		p.i++
		return b.String(), true
	}
	start := p.i
	for p.i < len(p.s) && strings.IndexByte(",:{}[] ;", p.s[p.i]) < 0 {
		p.i++
	}
	if p.i < len(p.s) && p.s[p.i] == ':' { // unquoted id such as minecraft:stone as a key
		return p.s[start:p.i], false
	}
	return p.s[start:p.i], false
}

func (p *snbt) value(depth int) any {
	p.skip()
	if p.i >= len(p.s) || depth > 64 {
		p.i = len(p.s)
		return nil
	}
	switch p.s[p.i] {
	case '{':
		p.i++
		m := map[string]any{}
		for {
			p.skip()
			if p.i >= len(p.s) {
				return m
			}
			if p.s[p.i] == '}' {
				p.i++
				return m
			}
			k, _ := p.token()
			p.skip()
			if p.i >= len(p.s) || p.s[p.i] != ':' {
				p.i = len(p.s)
				return m
			}
			p.i++
			m[k] = p.value(depth + 1)
		}
	case '[':
		p.i++
		if p.i+1 < len(p.s) && p.s[p.i+1] == ';' {
			p.i += 2
		}
		l := []any{}
		for {
			p.skip()
			if p.i >= len(p.s) {
				return l
			}
			if p.s[p.i] == ']' {
				p.i++
				return l
			}
			before := p.i
			l = append(l, p.value(depth+1))
			if p.i == before {
				p.i = len(p.s)
			}
		}
	}
	v, quoted := p.token()
	if !quoted {
		if n, err := strconv.ParseInt(strings.TrimRight(v, "bBsSlL"), 10, 64); err == nil {
			return n
		}
	}
	return v
}
