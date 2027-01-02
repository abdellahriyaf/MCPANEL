package api

// Export selected chunks of the world map as region files in a zip, so they can be put
// into another world's region folder. Only the chosen chunks are copied; the chunk data
// itself is kept byte for byte.

import (
	"archive/zip"
	"encoding/binary"
	"fmt"
	"io"
	"mime"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"mcpanel/internal/mc"
)

const (
	maxExportChunks = 4096
	maxChunkCoord   = 2000000
	exportSector    = 4096
)

type chunkExportReq struct {
	Dim    string   `json:"dim"`
	Chunks [][2]int `json:"chunks"`
}

type chunkPlan struct {
	off int64
	n   uint32 // length field: compression type byte plus compressed data
	at  uint32 // first sector in the exported region file
}

type regionPlan struct {
	x, z    int
	loc     [4096]byte // location table of the exported region file
	stamps  [4096]byte // timestamps, copied from the source
	entries []chunkPlan
}

// mapExport streams the selected chunks as a zip of .mca region files.
func (s *Server) mapExport(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req chunkExportReq
	if !decode(w, r, &req) {
		return
	}
	if req.Dim == "" {
		req.Dim = "overworld"
	}
	if req.Dim != "overworld" && req.Dim != "nether" && req.Dim != "end" {
		writeErr(w, 400, "dimension must be overworld, nether or end")
		return
	}
	if len(req.Chunks) == 0 {
		writeErr(w, 400, "select at least one chunk")
		return
	}
	if len(req.Chunks) > maxExportChunks {
		writeErr(w, 400, fmt.Sprintf("too many chunks at once (at most %d)", maxExportChunks))
		return
	}
	// The world must not change while it is read, so hold the server until the
	// download is finished.
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if st := s.statusOf(r, *i); !stopped(st.State) {
		writeErr(w, 409, "stop the server before exporting chunks")
		return
	}
	type key struct{ x, z int }
	type spot struct{ x, z int }
	seen := map[key]bool{}
	byRegion := map[key][]spot{}
	var order []key
	for _, p := range req.Chunks {
		x, z := p[0], p[1]
		if x < -maxChunkCoord || x > maxChunkCoord || z < -maxChunkCoord || z > maxChunkCoord {
			writeErr(w, 400, "chunk coordinates are out of range")
			return
		}
		if seen[key{x, z}] {
			continue
		}
		seen[key{x, z}] = true
		rk := key{x >> 5, z >> 5}
		if _, ok := byRegion[rk]; !ok {
			order = append(order, rk)
		}
		byRegion[rk] = append(byRegion[rk], spot{x, z})
	}
	sort.Slice(order, func(a, b int) bool {
		return order[a].z < order[b].z || order[a].z == order[b].z && order[a].x < order[b].x
	})

	var plans []regionPlan
	var missing []string
	exported := 0
	for _, rk := range order {
		_, f, st, err := mc.OpenDimRegion(i.Dir, req.Dim, rk.x, rk.z)
		if err != nil {
			for _, p := range byRegion[rk] {
				missing = append(missing, fmt.Sprintf("%d, %d", p.x, p.z))
			}
			continue
		}
		var head [8192]byte
		_, err = f.ReadAt(head[:], 0)
		if err != nil {
			f.Close()
			for _, p := range byRegion[rk] {
				missing = append(missing, fmt.Sprintf("%d, %d", p.x, p.z))
			}
			continue
		}
		plan := regionPlan{x: rk.x, z: rk.z}
		copy(plan.stamps[:], head[4096:])
		sector := uint32(2)
		spots := byRegion[rk]
		sort.Slice(spots, func(a, b int) bool {
			return spots[a].z < spots[b].z || spots[a].z == spots[b].z && spots[a].x < spots[b].x
		})
		for _, p := range spots {
			idx := (p.z&31)*32 + (p.x & 31)
			loc := binary.BigEndian.Uint32(head[idx*4:])
			first, count := loc>>8, loc&0xff
			if first < 2 || count == 0 {
				missing = append(missing, fmt.Sprintf("%d, %d", p.x, p.z))
				continue
			}
			off := int64(first) * exportSector
			if off+exportSector > st.Size() {
				missing = append(missing, fmt.Sprintf("%d, %d", p.x, p.z))
				continue
			}
			var h [5]byte
			if _, err := f.ReadAt(h[:], off); err != nil {
				missing = append(missing, fmt.Sprintf("%d, %d", p.x, p.z))
				continue
			}
			n := binary.BigEndian.Uint32(h[:4])
			// n < 1 is not a chunk; the high bit marks a chunk stored in an outside .mcc file,
			// which cannot be carried in a region file. The data must fit in the claimed sectors.
			if n < 1 || h[4]&0x80 != 0 || 4+uint64(n) > uint64(count)*exportSector || off+4+int64(n) > st.Size() {
				missing = append(missing, fmt.Sprintf("%d, %d", p.x, p.z))
				continue
			}
			need := uint32((uint64(4) + uint64(n) + exportSector - 1) / exportSector)
			if need > 0xff {
				missing = append(missing, fmt.Sprintf("%d, %d", p.x, p.z))
				continue
			}
			binary.BigEndian.PutUint32(plan.loc[idx*4:], sector<<8|need)
			plan.entries = append(plan.entries, chunkPlan{off: off, n: n, at: sector})
			sector += need
		}
		f.Close()
		if len(plan.entries) > 0 {
			plans = append(plans, plan)
			exported += len(plan.entries)
		}
	}
	if exported == 0 {
		writeErr(w, 404, "none of the selected chunks are in the world files")
		return
	}

	s.Audit.Log(c.User, "map.export", i.ID, "ok", fmt.Sprintf("%s: %d of %d chunks", req.Dim, exported, len(seen)))
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Minute))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "chunks-" + req.Dim + ".zip"}))
	w.Header().Set("X-Chunks-Exported", strconv.Itoa(exported))
	w.Header().Set("X-Chunks-Missing", strconv.Itoa(len(missing)))
	z := zip.NewWriter(w)
	now := time.Now()
	put := func(name, body string, method uint16) {
		h := &zip.FileHeader{Name: name, Method: method, Modified: now}
		fw, err := z.CreateHeader(h)
		if err != nil {
			panic(http.ErrAbortHandler)
		}
		if _, err := io.WriteString(fw, body); err != nil {
			panic(http.ErrAbortHandler)
		}
	}
	world, _, _ := mc.ListDimRegions(i.Dir, req.Dim)
	folder, _ := mc.RegionRel(i.Dir, world, req.Dim)
	note := "All selected chunks were found.\r\n"
	if len(missing) > 0 {
		note = fmt.Sprintf("%d selected chunks were not found and are not in these files.\r\n", len(missing))
	}
	put("README.txt", fmt.Sprintf("Chunks exported from the %s.\r\n\r\nEach r.X.Z.mca file holds only the chunks you selected, at their original positions.\r\nStop the server before you copy them, then put the files into the target world's\r\nregion folder (for example %s/). Files with the same name there are replaced.\r\n%s", req.Dim, folder, note), zip.Deflate)
	if len(missing) > 0 {
		sort.Strings(missing)
		body := "Chunk X, Z not found in the world files:\r\n" + strings.Join(missing, "\r\n") + "\r\n"
		put("missing-chunks.txt", body, zip.Deflate)
	}
	for _, p := range plans {
		_, f, _, err := mc.OpenDimRegion(i.Dir, req.Dim, p.x, p.z)
		if err != nil {
			panic(http.ErrAbortHandler)
		}
		h := &zip.FileHeader{Name: fmt.Sprintf("r.%d.%d.mca", p.x, p.z), Method: zip.Store, Modified: now}
		fw, err := z.CreateHeader(h)
		if err != nil {
			f.Close()
			panic(http.ErrAbortHandler)
		}
		if _, err := fw.Write(p.loc[:]); err != nil {
			f.Close()
			panic(http.ErrAbortHandler)
		}
		if _, err := fw.Write(p.stamps[:]); err != nil {
			f.Close()
			panic(http.ErrAbortHandler)
		}
		var pos uint32 = 2
		zero := make([]byte, exportSector)
		for _, e := range p.entries {
			if e.at > pos {
				for pad := (e.at - pos) * exportSector; pad > 0; {
					step := min(pad, uint32(len(zero)))
					if _, err := fw.Write(zero[:step]); err != nil {
						f.Close()
						panic(http.ErrAbortHandler)
					}
					pad -= step
				}
			}
			if _, err := io.Copy(fw, io.NewSectionReader(f, e.off, int64(4+e.n))); err != nil {
				f.Close()
				panic(http.ErrAbortHandler)
			}
			pos = e.at + (4+e.n+exportSector-1)/exportSector
			// Clear the rest of the last sector; the next chunk starts on a sector edge.
			done := e.at*exportSector + 4 + e.n
			if pad := pos*exportSector - done; pad > 0 {
				if _, err := fw.Write(zero[:pad]); err != nil {
					f.Close()
					panic(http.ErrAbortHandler)
				}
			}
		}
		f.Close()
	}
	if z.Close() != nil {
		panic(http.ErrAbortHandler)
	}
}
