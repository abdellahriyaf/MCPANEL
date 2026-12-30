package mc

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
)

func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }

// plainName turns a stored display name (plain or JSON text) into text.
func plainName(v any) string {
	if m := obj(v); m != nil {
		return component(m, 0)
	}
	s, _ := v.(string)
	var j any
	if json.Unmarshal([]byte(s), &j) == nil {
		if t, ok := j.(string); ok {
			return t
		}
		if m := obj(j); m != nil {
			return component(m, 0)
		}
	}
	return s
}

// itemTags summarises one item's data as readable text (1.20.5+ components or older tag).
func itemTags(item map[string]any) string {
	var out []string
	c, t := obj(item["components"]), obj(item["tag"])
	name := c["minecraft:custom_name"]
	if name == nil {
		name = obj(t["display"])["Name"]
	}
	if n := plainName(name); n != "" {
		out = append(out, "Named: "+n)
	}
	ench := func(id string, level any) {
		if i := strings.Index(id, ":"); i >= 0 {
			id = id[i+1:]
		}
		n, _ := level.(int64)
		out = append(out, strings.ReplaceAll(id, "_", " ")+" "+strconv.FormatInt(n, 10))
	}
	for _, k := range []string{"minecraft:enchantments", "minecraft:stored_enchantments"} {
		m := obj(c[k])
		if l := obj(m["levels"]); l != nil {
			m = l
		}
		ids := []string{}
		for id := range m {
			if strings.Contains(id, ":") {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		for _, id := range ids {
			ench(id, m[id])
		}
	}
	for _, k := range []string{"Enchantments", "StoredEnchantments"} {
		l, _ := t[k].([]any)
		for _, x := range l {
			if id, ok := obj(x)["id"].(string); ok {
				ench(id, obj(x)["lvl"])
			}
		}
	}
	// 1.12 and older: "ench" or "StoredEnchantments" with numbered ids.
	for _, k := range []string{"ench", "StoredEnchantments"} {
		l, _ := t[k].([]any)
		for _, x := range l {
			if n, ok := obj(x)["id"].(int64); ok {
				name, known := oldEnchantments[n]
				if !known {
					name = "enchantment " + strconv.FormatInt(n, 10)
				}
				ench(name, obj(x)["lvl"])
			}
		}
	}
	d, _ := c["minecraft:damage"].(int64)
	if d == 0 {
		d, _ = t["Damage"].(int64)
	}
	if d != 0 {
		out = append(out, "damage "+strconv.FormatInt(d, 10))
	}
	return strings.Join(out, ", ")
}

var oldEnchantments = map[int64]string{
	0:  "protection",
	1:  "fire_protection",
	2:  "feather_falling",
	3:  "blast_protection",
	4:  "projectile_protection",
	5:  "respiration",
	6:  "aqua_affinity",
	7:  "thorns",
	8:  "depth_strider",
	9:  "frost_walker",
	10: "binding_curse",
	16: "sharpness",
	17: "smite",
	18: "bane_of_arthropods",
	19: "knockback",
	20: "fire_aspect",
	21: "looting",
	22: "sweeping",
	32: "efficiency",
	33: "silk_touch",
	34: "unbreaking",
	35: "fortune",
	48: "power",
	49: "punch",
	50: "flame",
	51: "infinity",
	61: "luck_of_the_sea",
	62: "lure",
	70: "mending",
	71: "vanishing_curse",
}

// component reads the visible text of a JSON text component.
func component(v any, depth int) string {
	if s, ok := v.(string); ok {
		return s
	}
	m := obj(v)
	if m == nil || depth > 5 {
		return ""
	}
	s, _ := m["text"].(string)
	if s == "" {
		s, _ = m["translate"].(string)
	}
	for _, k := range []string{"with", "extra"} {
		list, _ := m[k].([]any)
		for _, c := range list {
			s += component(c, depth+1)
		}
	}
	return s
}
