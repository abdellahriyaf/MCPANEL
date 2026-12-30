package mc

import (
	"regexp"
	"slices"
	"strings"

	"mcpanel/internal/mcversion"
)

// Built-in vanilla data, chosen by the server's Minecraft version alone, so
// enchanting and effects work on any loader without a game jar, mod or export.
// Whatever the game files or an export do provide wins. Modded entries are
// never guessed.

// Numbers 1.12 uses for enchantments.
var oldEnchants = map[string]int{"protection": 0, "fire_protection": 1, "feather_falling": 2, "blast_protection": 3, "projectile_protection": 4, "respiration": 5, "aqua_affinity": 6, "thorns": 7, "depth_strider": 8, "frost_walker": 9, "binding_curse": 10, "sharpness": 16, "smite": 17, "bane_of_arthropods": 18, "knockback": 19, "fire_aspect": 20, "looting": 21, "sweeping": 22, "efficiency": 32, "silk_touch": 33, "unbreaking": 34, "fortune": 35, "power": 48, "punch": 49, "flame": 50, "infinity": 51, "luck_of_the_sea": 61, "lure": 62, "mending": 70, "vanishing_curse": 71}

// First release that has each entry added after 1.12. The central version
// check decides whether a server is new enough; these tables only hold names.
var enchantMin = map[string]string{"sweeping_edge": "1.11.1", "impaling": "1.13", "loyalty": "1.13", "riptide": "1.13", "channeling": "1.13",
	"multishot": "1.14", "piercing": "1.14", "quick_charge": "1.14", "soul_speed": "1.16", "swift_sneak": "1.19",
	"mending": "1.9", "frost_walker": "1.9", "binding_curse": "1.11", "vanishing_curse": "1.11",
	"density": "1.21", "breach": "1.21", "wind_burst": "1.21", "lunge": "1.21.11"}

var effectMin = map[string]string{"glowing": "1.9", "levitation": "1.9", "luck": "1.9", "unluck": "1.9", "slow_falling": "1.13", "conduit_power": "1.13",
	"dolphins_grace": "1.13", "bad_omen": "1.14", "hero_of_the_village": "1.14", "darkness": "1.19"}

func hasSince(v mcversion.Version, since string) bool {
	return since == "" || v.AtLeastVersion(since)
}

// Highest level of each effect that vanilla play itself can give. The effect
// command allows 256; the panel keeps to the game's own levels. Effects not
// listed here stop at level 1.
var effectMax = map[string]int{"speed": 2, "slowness": 6, "haste": 2, "mining_fatigue": 3, "strength": 2,
	"instant_health": 2, "instant_damage": 2, "jump_boost": 2, "regeneration": 2, "resistance": 4,
	"hunger": 3, "poison": 2, "wither": 2, "health_boost": 5, "absorption": 4, "bad_omen": 5,
	"hero_of_the_village": 5, "raid_omen": 5}

// CapEffects sets the highest level on every vanilla effect.
func CapEffects(r *Registry) {
	for i := range r.Effects {
		if n, ok := strings.CutPrefix(r.Effects[i].ID, "minecraft:"); ok {
			r.Effects[i].MaxLevel = max(1, effectMax[n])
		}
	}
}

// vanillaGear lists the enchantable vanilla items that exist in a version.
func vanillaGear(v mcversion.Version) []string {
	var out []string
	add := func(since string, ids ...string) {
		if hasSince(v, since) {
			out = append(out, ids...)
		}
	}
	set := func(since, materials, pieces string) {
		for _, m := range strings.Fields(materials) {
			for _, p := range strings.Fields(pieces) {
				add(since, m+"_"+p)
			}
		}
	}
	const armor, tools = "helmet chestplate leggings boots", "sword pickaxe axe shovel hoe"
	set("", "leather chainmail iron golden diamond", armor)
	set("", "wooden stone iron golden diamond", tools)
	set("1.16", "netherite", armor+" "+tools)
	set("1.21.9", "copper", armor+" "+tools)
	set("1.21.11", "wooden stone copper iron golden diamond netherite", "spear")
	add("", "bow", "fishing_rod", "shears", "flint_and_steel", "carrot_on_a_stick", "compass", "enchanted_book")
	add("1.9", "elytra", "shield")
	add("1.13", "trident", "turtle_helmet")
	add("1.14", "crossbow")
	add("1.17", "brush")
	add("1.21", "mace")
	return out
}

// AddVanillaFallback fills whatever the game files did not provide. It does
// nothing only when the server's version is unknown.
func AddVanillaFallback(r *Registry) {
	v := mcversion.Parse(r.MCVersion)
	if !v.Known {
		return
	}
	title := func(s string) string {
		w := strings.Split(s, "_")
		for i := range w {
			w[i] = strings.ToUpper(w[i][:1]) + w[i][1:]
		}
		return strings.Join(w, " ")
	}
	added := false
	// Without the client's item files, still know which gear can be enchanted.
	if r.Item("minecraft:diamond_sword") == nil {
		added = true
		for _, n := range vanillaGear(v) {
			if r.Item(n) == nil {
				r.Items = append(r.Items, RegItem{ID: "minecraft:" + n, Name: title(n)})
			}
		}
	}
	if len(r.Effects) == 0 {
		added = true
		all := strings.Fields("speed slowness haste mining_fatigue strength instant_health instant_damage jump_boost nausea regeneration resistance fire_resistance water_breathing invisibility blindness night_vision hunger weakness poison wither health_boost absorption saturation glowing levitation luck unluck slow_falling conduit_power dolphins_grace bad_omen hero_of_the_village darkness wind_charged weaving oozing infested raid_omen trial_omen breath_of_the_nautilus")
		since := map[string]string{"wind_charged": "1.21", "weaving": "1.21", "oozing": "1.21", "infested": "1.21", "raid_omen": "1.21", "trial_omen": "1.21", "breath_of_the_nautilus": "1.21.11"}
		for k, m := range effectMin {
			since[k] = m
		}
		for _, n := range all {
			if m, ok := since[n]; ok && !hasSince(v, m) {
				continue
			}
			r.Effects = append(r.Effects, RegEffect{ID: "minecraft:" + n, Name: title(n), Instant: n == "instant_health" || n == "instant_damage" || n == "saturation"})
		}
	}
	if len(r.Potions) == 0 {
		added = true
		add := func(id, name, since string, fx ...PotionEffect) {
			if hasSince(v, since) {
				r.Potions = append(r.Potions, RegPotion{ID: "minecraft:" + id, Name: name, Effects: fx})
			}
		}
		f := func(e string, secs, lvl int) PotionEffect {
			return PotionEffect{Effect: "minecraft:" + e, Seconds: secs, Level: lvl}
		}
		// kind: id, name, effect, normal, long, strong seconds, strong level
		for _, p := range []struct {
			id, name, fx         string
			normal, long, strong int
			strongLevel          int
			since                string
		}{
			{"night_vision", "Night Vision", "night_vision", 180, 480, 0, 0, "1.9"},
			{"invisibility", "Invisibility", "invisibility", 180, 480, 0, 0, "1.9"},
			{"leaping", "Leaping", "jump_boost", 180, 480, 90, 2, "1.9"},
			{"fire_resistance", "Fire Resistance", "fire_resistance", 180, 480, 0, 0, "1.9"},
			{"swiftness", "Swiftness", "speed", 180, 480, 90, 2, "1.9"},
			{"slowness", "Slowness", "slowness", 90, 240, 20, 4, "1.9"},
			{"water_breathing", "Water Breathing", "water_breathing", 180, 480, 0, 0, "1.9"},
			{"healing", "Healing", "instant_health", 1, 0, 1, 2, "1.9"},
			{"harming", "Harming", "instant_damage", 1, 0, 1, 2, "1.9"},
			{"poison", "Poison", "poison", 45, 90, 21, 2, "1.9"},
			{"regeneration", "Regeneration", "regeneration", 45, 90, 22, 2, "1.9"},
			{"strength", "Strength", "strength", 180, 480, 90, 2, "1.9"},
			{"weakness", "Weakness", "weakness", 90, 240, 0, 0, "1.9"},
			{"luck", "Luck", "luck", 300, 0, 0, 0, "1.9"},
			{"slow_falling", "Slow Falling", "slow_falling", 90, 240, 0, 0, "1.13"},
			{"wind_charged", "Wind Charging", "wind_charged", 180, 0, 0, 0, "1.21"},
			{"weaving", "Weaving", "weaving", 180, 0, 0, 0, "1.21"},
			{"oozing", "Oozing", "oozing", 180, 0, 0, 0, "1.21"},
			{"infested", "Infestation", "infested", 180, 0, 0, 0, "1.21"},
		} {
			add(p.id, p.name, p.since, f(p.fx, p.normal, 1))
			if p.long > 0 {
				add("long_"+p.id, p.name+" (longer)", p.since, f(p.fx, p.long, 1))
			}
			if p.strong > 0 {
				add("strong_"+p.id, p.name+" II+ (stronger)", p.since, f(p.fx, p.strong, p.strongLevel))
			}
		}
		add("turtle_master", "Turtle Master", "1.13", f("slowness", 20, 4), f("resistance", 20, 3))
		add("long_turtle_master", "Turtle Master (longer)", "1.13", f("slowness", 40, 4), f("resistance", 40, 3))
		add("strong_turtle_master", "Turtle Master (stronger)", "1.13", f("slowness", 20, 6), f("resistance", 20, 4))
	}
	before := len(r.Enchantments)
	addVanillaEnchants(r, v, title)
	CapEffects(r)
	if added || len(r.Enchantments) > before {
		r.Notes = []string{"Using the panel's built-in vanilla list for Minecraft " + r.MCVersion + "."}
		if len(r.MissingIcons) == 0 && before == 0 {
			r.Notes = append(r.Notes, "Item pictures appear when the panel can read the game files.")
		}
	}
}

func addVanillaEnchants(r *Registry, v mcversion.Version, title func(string) string) {
	const armor = `_(helmet|chestplate|leggings|boots)$`
	const gear = `_(helmet|chestplate|leggings|boots|sword|pickaxe|axe|shovel|hoe|spear)$|^(bow|crossbow|trident|mace|fishing_rod|shield|elytra|shears|flint_and_steel|carrot_on_a_stick|brush)$`
	protection := []string{"protection", "fire_protection", "blast_protection", "projectile_protection"}
	damage := []string{"sharpness", "smite", "bane_of_arthropods", "density", "breach"}
	list := []struct {
		name, items string
		max         int
		group       []string
	}{
		{"protection", armor, 4, protection}, {"fire_protection", armor, 4, protection}, {"blast_protection", armor, 4, protection}, {"projectile_protection", armor, 4, protection},
		{"thorns", armor, 3, nil}, {"respiration", `_helmet$`, 3, nil}, {"aqua_affinity", `_helmet$`, 1, nil}, {"feather_falling", `_boots$`, 4, nil},
		{"depth_strider", `_boots$`, 3, []string{"depth_strider", "frost_walker"}}, {"frost_walker", `_boots$`, 2, []string{"depth_strider", "frost_walker"}},
		{"soul_speed", `_boots$`, 3, nil}, {"swift_sneak", `_leggings$`, 3, nil},
		{"sharpness", `_(sword|axe|spear)$`, 5, damage}, {"smite", `_(sword|axe|spear)$|^mace$`, 5, damage}, {"bane_of_arthropods", `_(sword|axe|spear)$|^mace$`, 5, damage},
		{"density", `^mace$`, 5, damage}, {"breach", `^mace$`, 4, damage}, {"wind_burst", `^mace$`, 3, nil},
		{"knockback", `_(sword|spear)$`, 2, nil}, {"fire_aspect", `_(sword|spear)$|^mace$`, 2, nil}, {"looting", `_(sword|spear)$`, 3, nil}, {"sweeping_edge", `_sword$`, 3, nil},
		{"lunge", `_spear$`, 3, nil},
		{"efficiency", `_(pickaxe|axe|shovel|hoe)$|^shears$`, 5, nil},
		{"silk_touch", `_(pickaxe|axe|shovel|hoe)$`, 1, []string{"silk_touch", "fortune"}}, {"fortune", `_(pickaxe|axe|shovel|hoe)$`, 3, []string{"silk_touch", "fortune"}},
		{"power", `^bow$`, 5, nil}, {"punch", `^bow$`, 2, nil}, {"flame", `^bow$`, 1, nil}, {"infinity", `^bow$`, 1, []string{"infinity", "mending"}},
		{"multishot", `^crossbow$`, 1, []string{"multishot", "piercing"}}, {"piercing", `^crossbow$`, 4, []string{"multishot", "piercing"}}, {"quick_charge", `^crossbow$`, 3, nil},
		{"impaling", `^trident$`, 5, nil}, {"loyalty", `^trident$`, 3, []string{"loyalty", "riptide"}}, {"channeling", `^trident$`, 1, []string{"channeling", "riptide"}},
		{"riptide", `^trident$`, 3, []string{"riptide", "loyalty", "channeling"}},
		{"luck_of_the_sea", `^fishing_rod$`, 3, nil}, {"lure", `^fishing_rod$`, 3, nil},
		{"unbreaking", gear, 3, nil}, {"mending", gear, 1, []string{"infinity", "mending"}},
		{"binding_curse", armor + `|^elytra$`, 1, nil}, {"vanishing_curse", gear + `|^compass$`, 1, nil},
	}
	for _, e := range list {
		if m, ok := enchantMin[e.name]; ok && !hasSince(v, m) {
			continue
		}
		if r.Enchant("minecraft:"+e.name) != nil {
			continue // the game's own data wins
		}
		re := regexp.MustCompile(e.items)
		en := RegEnchant{ID: "minecraft:" + e.name, Name: title(e.name), MaxLevel: e.max, Supported: []string{}}
		for _, it := range r.Items {
			if n, ok := strings.CutPrefix(it.ID, "minecraft:"); ok && re.MatchString(n) {
				en.Supported = append(en.Supported, it.ID)
			}
		}
		for _, other := range e.group {
			if other != e.name && !slices.Contains(en.Exclusive, "minecraft:"+other) {
				en.Exclusive = append(en.Exclusive, "minecraft:"+other)
			}
		}
		if v.Before(13, 0) {
			key := e.name
			if key == "sweeping_edge" {
				key = "sweeping"
			}
			id, ok := oldEnchants[key]
			if !ok {
				continue
			}
			en.NumericID = &id
		}
		r.Enchantments = append(r.Enchantments, en)
	}
}
