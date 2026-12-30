package api

import (
	"crypto/sha512"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"mcpanel/internal/mc"
)

// modUpdates says which enabled mods have a different newest version on Modrinth.
// Files that Modrinth does not know (CurseForge only, own builds) are not listed.
func (s *Server) modUpdates(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	d, err := s.detection(*i)
	if err != nil || d.Loader == "unknown" || d.MinecraftVersion == "" {
		writeErr(w, 422, "the server's version and loader were not detected")
		return
	}
	sub := d.Profile.ModDirectory
	if sub == "" {
		sub = d.Profile.PluginDirectory
	}
	list, err := mc.ListJars(i.Dir, sub)
	if err != nil {
		writeErr(w, 422, "could not read the mod folder")
		return
	}
	files := map[string]string{} // SHA-512 to file name
	for _, m := range list {
		if strings.HasSuffix(m.Name, ".disabled") || m.Size > stagedJarLimit {
			continue
		}
		f, st, err := mc.OpenInside(i.Dir, "./"+filepath.Join(sub, m.Name), os.O_RDONLY)
		if err != nil {
			continue
		}
		h := sha512.New()
		if st.Mode().IsRegular() {
			if _, err := io.Copy(h, io.LimitReader(f, stagedJarLimit)); err == nil {
				files[hex.EncodeToString(h.Sum(nil))] = m.Name
			}
		}
		f.Close()
	}
	out := []map[string]string{}
	missing := []map[string]string{}
	if len(files) > 0 {
		hashes := make([]string, 0, len(files))
		for h := range files {
			hashes = append(hashes, h)
		}
		known, err := s.Modr.Identify(r.Context(), hashes)
		if err != nil {
			writeErr(w, 502, err.Error())
			return
		}
		have := map[string]bool{}
		for _, cur := range known {
			have[cur.ProjectID] = true
		}
		need := map[string]string{} // missing project to the file that needs it
		for h, cur := range known {
			for _, dep := range cur.Deps {
				if dep.Type == "required" && dep.ProjectID != "" && !have[dep.ProjectID] {
					need[dep.ProjectID] = files[h]
				}
			}
		}
		ids := make([]string, 0, len(need))
		for id := range need {
			ids = append(ids, id)
		}
		titles := s.Modr.Titles(r.Context(), ids)
		for id, by := range need {
			title := titles[id]
			if title == "" {
				title = id
			}
			missing = append(missing, map[string]string{"project": id, "title": title, "neededBy": by})
		}
		for h, cur := range known {
			v, err := s.Modr.LatestVersion(r.Context(), cur.ProjectID, d.MinecraftVersion, d.Loader)
			if err != nil || files[h] == "" {
				continue
			}
			same := v.ID == cur.ID || v.Date < cur.Date // never offer an older build
			if !same {
				out = append(out, map[string]string{"name": files[h], "project": cur.ProjectID, "version": v.Number})
			}
		}
	}
	writeJSON(w, 200, map[string]any{"updates": out, "missing": missing, "checked": len(files)})
}
