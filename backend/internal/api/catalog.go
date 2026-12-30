package api

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"mcpanel/internal/config"
	"mcpanel/internal/mc"
	"mcpanel/internal/mcversion"
	"mcpanel/internal/modrinth"
)

var (
	catalogKinds = []string{"mod", "plugin", "datapack", "modpack"}
	catalogSorts = []string{"relevance", "downloads", "follows", "newest", "updated"}
	categoryRe   = regexp.MustCompile(`^[a-z-]{0,30}$`)
)

// datapackDir is the datapacks folder of the active world, relative to the server folder.
func datapackDir(dir string) string {
	level := "world"
	if p, err := mc.ReadProperties(dir); err == nil && p["level-name"] != "" {
		level = p["level-name"]
	}
	return filepath.Join(level, "datapacks")
}

// datapacksAvailable reports whether the game has datapacks (Minecraft 1.13+).
// Unrecognised version strings are allowed rather than blocking a newer release.
func datapacksAvailable(v string) bool { return !mcversion.Parse(v).Before(13, 0) }

// catalogTarget picks the loader to ask Modrinth for and the folder that receives the file.
func (s *Server) catalogTarget(i config.Instance, kind string) (mcVersion, loader, dir string, ok bool) {
	d, err := s.detection(i)
	if err != nil || d.MinecraftVersion == "" {
		return "", "", "", false
	}
	if kind == "datapack" {
		if !datapacksAvailable(d.MinecraftVersion) {
			return "", "", "", false
		}
		return d.MinecraftVersion, "datapack", datapackDir(i.Dir), true
	}
	dir = d.Profile.ModDirectory
	if dir == "" {
		dir = d.Profile.PluginDirectory
	}
	return d.MinecraftVersion, d.Loader, dir, dir != "" && d.Loader != "unknown"
}

func (s *Server) catalogSearch(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	p := r.URL.Query()
	q := modrinth.Query{Text: p.Get("q"), Kind: p.Get("type"), Sort: p.Get("sort"), Category: p.Get("category")}
	q.Offset, _ = strconv.Atoi(p.Get("offset"))
	if len(q.Text) > 100 || !slices.Contains(catalogKinds, q.Kind) || !slices.Contains(catalogSorts, q.Sort) || !categoryRe.MatchString(q.Category) || q.Offset < 0 || q.Offset > 1000 {
		writeErr(w, 400, "invalid search filter")
		return
	}
	v, l, _, ok := s.catalogTarget(*i, q.Kind)
	if !ok {
		writeErr(w, 422, "this server's loader and Minecraft version do not support this kind of content")
		return
	}
	q.MCVersion, q.Loader = v, l
	hits, total, err := s.Modr.Find(r.Context(), q)
	if err != nil {
		writeErr(w, 502, "the catalogue is not reachable right now")
		return
	}
	writeJSON(w, 200, map[string]any{"hits": hits, "total": total, "mcVersion": v, "loader": l})
}

// catalogVersions lists the compatible versions of one project with their dependencies.
func (s *Server) catalogVersions(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	kind := r.URL.Query().Get("type")
	v, l, _, ok := s.catalogTarget(*i, kind)
	if !ok || !slices.Contains(catalogKinds, kind) {
		writeErr(w, 422, "versions are not available for this server")
		return
	}
	vs, err := s.Modr.Versions(r.Context(), r.PathValue("pid"), v, l)
	if err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	if len(vs) > 30 {
		vs = vs[:30]
	}
	ids := []string{}
	for _, ver := range vs {
		for _, d := range ver.Deps {
			if d.ProjectID != "" && !slices.Contains(ids, d.ProjectID) && len(ids) < 40 {
				ids = append(ids, d.ProjectID)
			}
		}
	}
	titles := s.Modr.Titles(r.Context(), ids)
	out := []map[string]any{}
	for _, ver := range vs {
		deps := []map[string]string{}
		for _, d := range ver.Deps {
			if d.ProjectID != "" && (d.Type == "required" || d.Type == "optional" || d.Type == "incompatible") {
				title := titles[d.ProjectID]
				if title == "" {
					title = d.ProjectID
				}
				deps = append(deps, map[string]string{"project": d.ProjectID, "title": title, "type": d.Type})
			}
		}
		out = append(out, map[string]any{"id": ver.ID, "number": ver.Number, "channel": ver.Type, "date": ver.Date, "downloads": ver.Downloads, "dependencies": deps})
	}
	writeJSON(w, 200, map[string]any{"versions": out})
}

func (s *Server) datapacksInstalled(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	packs := []string{}
	p, err := mc.SafeJoin(i.Dir, datapackDir(i.Dir))
	if err == nil {
		es, _ := os.ReadDir(p)
		for _, e := range es {
			if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".zip") {
				packs = append(packs, e.Name())
			}
		}
	}
	sort.Strings(packs)
	writeJSON(w, 200, map[string]any{"packs": packs})
}

func (s *Server) datapackRemove(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req nameReq
	if !decode(w, r, &req) {
		return
	}
	if !req.Confirm {
		confirmNeeded(w, "mods.remove")
		return
	}
	if !modrinth.ValidFile(req.Name) || !strings.HasSuffix(req.Name, ".zip") {
		writeErr(w, 422, "invalid datapack file name")
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if st := s.statusOf(r, *i); !stopped(st.State) {
		writeErr(w, 409, "stop the server before removing a datapack")
		return
	}
	p, err := mc.SafeJoin(i.Dir, filepath.Join(datapackDir(i.Dir), req.Name))
	if err == nil {
		var fi os.FileInfo
		if fi, err = os.Lstat(p); err == nil && fi.Mode().IsRegular() {
			err = os.Remove(p)
		}
	}
	if err != nil {
		writeErr(w, 422, "datapack not found")
		return
	}
	s.Audit.Log(c.User, "mods.remove", i.ID, "ok", req.Name)
	writeJSON(w, 200, map[string]any{"ok": true})
}
