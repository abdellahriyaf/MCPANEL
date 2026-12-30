package api

// World map pictures, cached in <dataDir>/map. A tile is redrawn when its region file changes.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"mcpanel/internal/mc"
)

// One tile at a time: drawing must not starve other programs on the machine.
var mapSlot = make(chan struct{}, 1)

// mapTimeout bounds the work for one tile.
var mapTimeout = 2 * time.Minute

func (s *Server) worldMap(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	world, regions, err := mc.ListDimRegions(i.Dir, dimOf(r))
	if err != nil {
		writeErr(w, 404, "the world files cannot be read")
		return
	}
	folder, _ := mc.RegionRel(i.Dir, world, dimOf(r))
	writeJSON(w, 200, map[string]any{"folder": folder, "world": world, "regions": regions, "truncated": len(regions) == mc.MaxRegions, "dimensions": mc.ModdedDimensions(i.Dir, world)})
}

func (s *Server) mapTile(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	x, ex := strconv.Atoi(r.URL.Query().Get("x"))
	z, ez := strconv.Atoi(r.URL.Query().Get("z"))
	if ex != nil || ez != nil {
		writeErr(w, 400, "x and z must be numbers")
		return
	}
	var level *int
	if q := r.URL.Query().Get("y"); q != "" {
		y, err := strconv.Atoi(q)
		if err != nil || y < mc.MinLevel || y > mc.MaxLevel {
			writeErr(w, 400, "y must be a number from -2032 to 2031")
			return
		}
		level = &y
	}
	select {
	case mapSlot <- struct{}{}:
		defer func() { <-mapSlot }()
	case <-r.Context().Done():
		return
	}
	biomes := r.URL.Query().Get("biomes") == "1"
	if biomes {
		level = nil
	}
	dim := dimOf(r)
	world, f, st, err := mc.OpenDimRegion(i.Dir, dim, x, z)
	if err != nil {
		writeErr(w, 404, "no such map area")
		return
	}
	defer f.Close()
	art := s.art(r.Context(), *i)
	// "v3" must change when the drawing changes, so old pictures are not reused.
	dir := filepath.Join(s.Cfg.DataDir, "map", "v3", i.ID, fmt.Sprintf("%x", sha256.Sum256([]byte(world+art.print)))[:16])
	if dim != "overworld" {
		dir = filepath.Join(dir, dim)
	}
	var modColors biomeSet
	if biomes {
		modColors = modBiomeColors(i.Dir, world)
		// "biomes4" must change when biome colours change
		dir = filepath.Join(dir, "biomes4", fmt.Sprintf("%x", sha256.Sum256([]byte(modColors.state)))[:8])
	} else if level != nil {
		dir = filepath.Join(dir, fmt.Sprintf("y%d", *level))
	}
	out := filepath.Join(dir, fmt.Sprintf("r.%d.%d.png", x, z))
	var b []byte
	if c, err := os.Stat(out); err == nil && c.ModTime().Equal(st.ModTime()) {
		b, _ = os.ReadFile(out)
		if level != nil {
			now := time.Now() // a level that is looked at again counts as used
			_ = os.Chtimes(dir, now, now)
		}
	}
	if len(b) == 0 {
		// A region that was too much to draw is not tried again until the file changes.
		if t, ok := s.mapFailed.Load(out); ok && t.(time.Time).Equal(st.ModTime()) {
			writeErr(w, 500, "this map area could not be drawn")
			return
		}
		c, cancel := context.WithTimeout(r.Context(), mapTimeout)
		defer cancel()
		var img *image.NRGBA
		var skipped int
		if biomes {
			img, skipped, err = mc.DrawBiomes(c, f, modColors.colors)
		} else {
			img, skipped, err = mc.Draw(c, f, dim == "nether", level, art.colors)
		}
		if errors.Is(err, mc.ErrTooComplex) || (errors.Is(err, context.DeadlineExceeded) && r.Context().Err() == nil) {
			s.mapFailed.Store(out, st.ModTime())
			log.Printf("map: %s r.%d.%d: %v", i.ID, x, z, err)
		}
		var buf bytes.Buffer
		if err != nil || png.Encode(&buf, img) != nil {
			writeErr(w, 500, "this map area could not be drawn")
			return
		}
		if skipped > 0 {
			log.Printf("map: %s r.%d.%d: %d chunks could not be read", i.ID, x, z, skipped)
		}
		b = buf.Bytes()
		if err := saveTile(dir, out, b, st); err != nil {
			log.Printf("map: cannot cache a tile: %v", err) // still send the picture
		} else {
			if level != nil {
				pruneLevels(dir)
			}
			trimCache(filepath.Join(s.Cfg.DataDir, "map", "v3", i.ID), out, maxMapCache)
		}
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(b)
}

var extraDim = regexp.MustCompile(`^([a-z0-9_-]+:[a-z0-9_-]+|DIM-?[0-9]{1,6})$`)

func dimOf(r *http.Request) string {
	switch d := r.URL.Query().Get("dim"); d {
	case "":
		return "overworld"
	case "overworld", "nether", "end":
		return d
	}
	if d := r.URL.Query().Get("dim"); extraDim.MatchString(d) {
		return d
	}
	return "unknown" // refused by mc
}

// Every Y level has its own pictures. Only the latest few levels are kept, so that trying many
// levels cannot fill the disk.
const keptLevels = 8

func pruneLevels(current string) {
	parent := filepath.Dir(current)
	ents, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	type level struct {
		path string
		used time.Time
	}
	var others []level
	for _, e := range ents {
		p := filepath.Join(parent, e.Name())
		if fi, err := e.Info(); err == nil && e.IsDir() && strings.HasPrefix(e.Name(), "y") && p != current {
			others = append(others, level{p, fi.ModTime()})
		}
	}
	sort.Slice(others, func(a, b int) bool { return others[a].used.After(others[b].used) })
	for _, l := range others[min(len(others), keptLevels-1):] {
		if err := os.RemoveAll(l.path); err != nil {
			log.Printf("map: cannot remove old pictures: %v", err)
		}
	}
}

// maxMapCache bounds the pictures kept for one server, over all its worlds, dimensions and levels.
var maxMapCache int64 = 512 << 20

// trimCache removes pictures until the cache fits, other worlds first. keep is the one just drawn.
func trimCache(root, keep string, limit int64) {
	type file struct {
		path string
		size int64
		same bool
		at   time.Time
	}
	rel, err := filepath.Rel(root, keep)
	if err != nil {
		return
	}
	world, _, _ := strings.Cut(rel, string(filepath.Separator))
	current := filepath.Join(root, world) + string(filepath.Separator)
	var files []file
	var total int64
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			total += fi.Size()
			if p != keep {
				files = append(files, file{p, fi.Size(), strings.HasPrefix(p, current), fi.ModTime()})
			}
		}
		return nil
	})
	if total <= limit {
		return
	}
	sort.Slice(files, func(a, b int) bool {
		if files[a].same != files[b].same {
			return !files[a].same
		}
		return files[a].at.Before(files[b].at)
	})
	for _, f := range files {
		if total <= limit {
			return
		}
		if err := os.Remove(f.path); err != nil {
			log.Printf("map: cannot remove old pictures: %v", err)
			continue
		}
		total -= f.size
	}
}

// saveTile writes the picture and gives it the region file's time.
func saveTile(dir, out string, b []byte, src os.FileInfo) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp := out + ".tmp"
	if err := os.WriteFile(tmp, b, 0o640); err != nil {
		return err
	}
	if err := os.Chtimes(tmp, src.ModTime(), src.ModTime()); err != nil {
		return err
	}
	return os.Rename(tmp, out)
}
