package mc

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Minecraft 26.1 moved player files to players/data and every dimension below
// dimensions/minecraft. Paper before 26.1 kept the Nether and End in folders
// next to the world. These helpers pick whichever layout is on disk. Callers
// still open the result through the confined path functions.

func pickRel(dir string, rels ...string) string {
	for _, rel := range rels {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil {
			return rel
		}
	}
	return rels[len(rels)-1]
}

// pickRegions picks the candidate holding the most recently saved chunks. A
// server that changed software or version can keep empty or old folders behind.
func pickRegions(dir string, rels ...string) string {
	best, newest := "", int64(0)
	for _, rel := range rels {
		p, err := SafeJoin(dir, rel)
		if err != nil {
			continue
		}
		files, _ := filepath.Glob(filepath.Join(p, "r.*.mca"))
		for _, f := range files {
			if fi, err := os.Lstat(f); err == nil && fi.Mode().IsRegular() && fi.Size() >= 8192 && fi.ModTime().UnixNano() > newest {
				best, newest = rel, fi.ModTime().UnixNano()
			}
		}
	}
	if best == "" {
		// keep the usual last choice, not a container copy that does not exist
		return pickRel(dir, rels...)
	}
	return best
}

func playerRel(dir, world, uuid string) string {
	name := uuid + ".dat"
	return pickRel(dir, world+"/players/data/"+name, world+"/playerdata/"+name)
}

// RegionRel is the region folder of a dimension, relative to the server folder.
func RegionRel(dir, world, dim string) (string, bool) {
	modern := world + "/dimensions/minecraft/"
	// Bukkit servers may keep their worlds in another folder (bukkit.yml).
	pick := func(rels ...string) string {
		if c := worldContainer(dir); c != "" {
			for _, rel := range rels[:len(rels):len(rels)] {
				rels = append(rels, c+"/"+rel)
			}
		}
		return pickRegions(dir, rels...)
	}
	switch dim {
	case "overworld":
		return pick(modern+"overworld/region", world+"/region"), true
	case "nether":
		return pick(modern+"the_nether/region", world+"_nether/DIM-1/region", world+"/DIM-1/region"), true
	case "end":
		return pick(modern+"the_end/region", world+"_the_end/DIM1/region", world+"/DIM1/region"), true
	}
	// Modded dimensions: "namespace:name" (1.16+) or a Forge "DIM7" folder.
	if m := moddedDimRe.FindStringSubmatch(dim); m != nil && m[1] != "minecraft" && !strings.Contains("/"+m[1]+"/"+m[2]+"/", "/../") && path.Clean(m[2]) == m[2] && !strings.HasPrefix(m[2], "/") && m[2] != ".." && m[1] != ".." && m[1] != "." {
		return world + "/dimensions/" + m[1] + "/" + m[2] + "/region", true
	}
	if oldModDimRe.MatchString(dim) {
		return world + "/" + dim + "/region", true
	}
	return "", false
}

var (
	moddedDimRe = regexp.MustCompile(`^([a-z0-9_.-]+):([a-z0-9_./-]+)$`)
	oldModDimRe = regexp.MustCompile(`^DIM-?[0-9]{1,6}$`)
)

// ModdedDimensions lists the extra dimensions that have region files.
func ModdedDimensions(dir, world string) []string {
	out := []string{}
	var found []string
	for _, depth := range []string{"*/*", "*/*/*", "*/*/*/*"} {
		more, _ := fs.Glob(os.DirFS(dir), path.Join(world, "dimensions", depth, "region"))
		found = append(found, more...)
	}
	old, _ := fs.Glob(os.DirFS(dir), path.Join(world, "DIM*/region"))
	for _, p := range append(found, old...) {
		parts := strings.Split(p, "/")
		n := len(parts)
		id := parts[n-2]
		if i := slices.Index(parts, "dimensions"); i >= 0 && i+2 < n-1 {
			id = parts[i+1] + ":" + strings.Join(parts[i+2:n-1], "/")
		}
		if id == "DIM1" || id == "DIM-1" {
			continue
		}
		if _, ok := RegionRel(dir, world, id); ok && len(out) < 100 {
			out = append(out, id)
		}
	}
	return out
}

var containerRe = regexp.MustCompile(`(?m)^[ \t]+world-container:[ \t]*['"]?([A-Za-z0-9_./-]+)['"]?[ \t]*\r?$`)

// worldContainer is Bukkit's world folder setting, if it stays inside the server.
func worldContainer(dir string) string {
	f, st, err := openRegular(dir, "bukkit.yml", os.O_RDONLY)
	if err != nil {
		return ""
	}
	defer f.Close()
	b := make([]byte, min(st.Size(), 64<<10))
	n, _ := f.Read(b)
	m := containerRe.FindSubmatch(b[:n])
	if m == nil {
		return ""
	}
	c := path.Clean(string(m[1]))
	if c == "." || path.IsAbs(c) || c == ".." || strings.HasPrefix(c, "../") {
		return ""
	}
	return c
}
