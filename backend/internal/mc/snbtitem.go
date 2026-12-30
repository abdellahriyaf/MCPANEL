package mc

// Typed SNBT for rewriting one live item without losing its data. The server
// prints a held item as SNBT (numbers keep their b/s/L/f/d suffix, strings are
// quoted); this parser keeps both the order and the exact type of every value
// it does not change.

import (
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type snbtNode struct {
	kind   byte // 'c' compound, 'l' list, 's' string, 'n' plain token (number, true, false)
	raw    string
	prefix string // "B", "I" or "L" for typed arrays
	keys   []string
	kids   map[string]*snbtNode
	list   []*snbtNode
}

// Keys that need no quotes; namespaced ids (with a colon) are quoted.
var plainKeyRe = regexp.MustCompile(`^[A-Za-z0-9_.+-]+$`)

var errSNBT = errors.New("could not read the item data printed by the server")

type snbtParser struct {
	s string
	i int
}

func parseTypedSNBT(s string) (*snbtNode, error) {
	p := &snbtParser{s: s}
	p.ws()
	n, err := p.value(0)
	if err != nil {
		return nil, err
	}
	p.ws()
	if p.i != len(s) {
		return nil, errSNBT
	}
	return n, nil
}

func (p *snbtParser) ws() {
	for p.i < len(p.s) && strings.IndexByte(" \t\r\n", p.s[p.i]) >= 0 {
		p.i++
	}
}

func (p *snbtParser) value(depth int) (*snbtNode, error) {
	p.ws()
	if p.i >= len(p.s) || depth > 64 {
		return nil, errSNBT
	}
	switch p.s[p.i] {
	case '{':
		p.i++
		n := &snbtNode{kind: 'c', kids: map[string]*snbtNode{}}
		p.ws()
		if p.i < len(p.s) && p.s[p.i] == '}' {
			p.i++
			return n, nil
		}
		for {
			p.ws()
			key, err := p.key()
			if err != nil {
				return nil, err
			}
			p.ws()
			if p.i >= len(p.s) || p.s[p.i] != ':' {
				return nil, errSNBT
			}
			p.i++
			v, err := p.value(depth + 1)
			if err != nil {
				return nil, err
			}
			if _, ok := n.kids[key]; !ok {
				n.keys = append(n.keys, key)
			}
			n.kids[key] = v
			p.ws()
			if p.i >= len(p.s) {
				return nil, errSNBT
			}
			if p.s[p.i] == ',' {
				p.i++
				continue
			}
			if p.s[p.i] == '}' {
				p.i++
				return n, nil
			}
			return nil, errSNBT
		}
	case '[':
		p.i++
		n := &snbtNode{kind: 'l'}
		if p.i+1 < len(p.s) && p.s[p.i+1] == ';' && strings.IndexByte("BIL", p.s[p.i]) >= 0 {
			n.prefix = string(p.s[p.i])
			p.i += 2
		}
		p.ws()
		if p.i < len(p.s) && p.s[p.i] == ']' {
			p.i++
			return n, nil
		}
		for {
			v, err := p.value(depth + 1)
			if err != nil {
				return nil, err
			}
			n.list = append(n.list, v)
			p.ws()
			if p.i >= len(p.s) {
				return nil, errSNBT
			}
			if p.s[p.i] == ',' {
				p.i++
				continue
			}
			if p.s[p.i] == ']' {
				p.i++
				return n, nil
			}
			return nil, errSNBT
		}
	case '"', '\'':
		s, err := p.quoted()
		if err != nil {
			return nil, err
		}
		return &snbtNode{kind: 's', raw: s}, nil
	}
	start := p.i
	for p.i < len(p.s) && strings.IndexByte(" \t\r\n,{}[]", p.s[p.i]) < 0 {
		p.i++
	}
	if p.i == start {
		return nil, errSNBT
	}
	return &snbtNode{kind: 'n', raw: p.s[start:p.i]}, nil
}

func (p *snbtParser) key() (string, error) {
	if p.i >= len(p.s) {
		return "", errSNBT
	}
	if p.s[p.i] == '"' || p.s[p.i] == '\'' {
		return p.quoted()
	}
	start := p.i
	for p.i < len(p.s) && strings.IndexByte(" \t\r\n:,{}[]", p.s[p.i]) < 0 {
		p.i++
	}
	if p.i == start {
		return "", errSNBT
	}
	return p.s[start:p.i], nil
}

func (p *snbtParser) quoted() (string, error) {
	q := p.s[p.i]
	p.i++
	var b strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		p.i++
		if c == q {
			return b.String(), nil
		}
		if c == '\\' {
			if p.i >= len(p.s) {
				return "", errSNBT
			}
			c = p.s[p.i]
			p.i++
		}
		b.WriteByte(c)
	}
	return "", errSNBT
}

func quoteSNBT(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func (n *snbtNode) write(b *strings.Builder) {
	switch n.kind {
	case 'c':
		b.WriteByte('{')
		for i, k := range n.keys {
			v, ok := n.kids[k]
			if !ok {
				continue
			}
			if i > 0 {
				b.WriteByte(',')
			}
			if plainKeyRe.MatchString(k) {
				b.WriteString(k)
			} else {
				b.WriteString(quoteSNBT(k))
			}
			b.WriteByte(':')
			v.write(b)
		}
		b.WriteByte('}')
	case 'l':
		b.WriteByte('[')
		if n.prefix != "" {
			b.WriteString(n.prefix)
			b.WriteByte(';')
		}
		for i, v := range n.list {
			if i > 0 {
				b.WriteByte(',')
			}
			v.write(b)
		}
		b.WriteByte(']')
	case 's':
		b.WriteString(quoteSNBT(n.raw))
	default:
		b.WriteString(n.raw)
	}
}

func (n *snbtNode) String() string {
	var b strings.Builder
	n.write(&b)
	return b.String()
}

func (n *snbtNode) get(k string) *snbtNode {
	if n == nil || n.kind != 'c' {
		return nil
	}
	return n.kids[k]
}

func (n *snbtNode) set(k string, v *snbtNode) {
	if n.kids == nil {
		n.kids = map[string]*snbtNode{}
	}
	if _, ok := n.kids[k]; !ok {
		n.keys = append(n.keys, k)
	}
	n.kids[k] = v
}

func (n *snbtNode) del(k string) {
	if n == nil || n.kind != 'c' {
		return
	}
	if _, ok := n.kids[k]; !ok {
		return
	}
	delete(n.kids, k)
	for i, x := range n.keys {
		if x == k {
			n.keys = append(n.keys[:i], n.keys[i+1:]...)
			break
		}
	}
}

func (n *snbtNode) str() string {
	if n != nil && n.kind == 's' {
		return n.raw
	}
	return ""
}

// num reads a plain numeric token (with an optional b/s/L/f/d suffix).
func (n *snbtNode) num() (int, bool) {
	if n == nil || n.kind != 'n' {
		return 0, false
	}
	v := strings.TrimRight(n.raw, "bBsSlLfFdD")
	if strings.ContainsAny(v, ".eE") {
		f, err := strconv.ParseFloat(v, 64)
		return int(f), err == nil
	}
	i, err := strconv.ParseInt(v, 10, 64)
	return int(i), err == nil
}

func numNode(v int) *snbtNode { return &snbtNode{kind: 'n', raw: strconv.Itoa(v)} }

func strNode(s string) *snbtNode { return &snbtNode{kind: 's', raw: s} }

func shortNumNode(v int) *snbtNode { return &snbtNode{kind: 'n', raw: strconv.Itoa(v) + "s"} }

func sortedKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
