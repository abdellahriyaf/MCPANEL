package api

// Mods and datapacks may describe each biome, with its colours, in
// data/<mod>/worldgen/biome/<name>.json. The map uses those where they exist.

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

var biomeFileRe = regexp.MustCompile(`^data/([a-z0-9_.-]+)/worldgen/biome/([a-z0-9_./-]+)\.json$`)

type biomeSet struct {
	state  string
	colors map[string]color.NRGBA
}

var biomeSets sync.Map // server folder -> biomeSet

func readBiomeColors(z *zip.Reader, out map[string]color.NRGBA) {
	for _, f := range z.File {
		m := biomeFileRe.FindStringSubmatch(f.Name)
		if m == nil || m[1] == "minecraft" || f.UncompressedSize64 > 256<<10 || len(out) >= 4000 {
			continue
		}
		r, err := f.Open()
		if err != nil {
			continue
		}
		var b struct {
			Effects map[string]any `json:"effects"`
		}
		err = json.NewDecoder(io.LimitReader(r, 256<<10)).Decode(&b)
		r.Close()
		if err != nil {
			continue
		}
		for _, k := range []string{"grass_color", "foliage_color", "water_color", "fog_color"} {
			if n, ok := b.Effects[k].(float64); ok {
				v := uint32(int64(n))
				out[m[1]+":"+m[2]] = color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
				break
			}
		}
	}
}

// modBiomeColors reads a server's mod jars and world datapack zips, and again
// only when they change. state changes with them, for the picture cache.
func modBiomeColors(dir, world string) biomeSet {
	jars, _ := filepath.Glob(filepath.Join(dir, "mods", "*.jar"))
	packs, _ := filepath.Glob(filepath.Join(dir, filepath.Base(world), "datapacks", "*.zip"))
	files := append(jars, packs...)
	state := ""
	for _, p := range files {
		if st, err := os.Lstat(p); err == nil && st.Mode().IsRegular() {
			state += fmt.Sprint(p, st.Size(), st.ModTime().UnixNano())
		}
	}
	if v, ok := biomeSets.Load(dir); ok && v.(biomeSet).state == state {
		return v.(biomeSet)
	}
	set := biomeSet{state, map[string]color.NRGBA{}}
	for _, p := range files {
		if st, err := os.Lstat(p); err != nil || !st.Mode().IsRegular() {
			continue
		}
		if z, err := zip.OpenReader(p); err == nil {
			readBiomeColors(&z.Reader, set.colors)
			z.Close()
		}
	}
	biomeSets.Store(dir, set)
	return set
}
