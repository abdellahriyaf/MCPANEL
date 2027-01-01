package api

import (
	"archive/zip"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"mcpanel/internal/config"
	"mcpanel/internal/mc"
)

// cfModpack installs a CurseForge pack zip. Existing files are kept.
func (s *Server) cfModpack(w http.ResponseWriter, r *http.Request, c ctx, i config.Instance, key, version, archive, stage string, id int) {
	defer setProgress("", 0, 0)
	z, err := zip.OpenReader(archive)
	if err != nil {
		writeErr(w, 422, "the pack is not a readable zip")
		return
	}
	defer z.Close()
	var manifest struct {
		Minecraft struct {
			Version string `json:"version"`
		} `json:"minecraft"`
		Overrides string `json:"overrides"`
		Files     []struct {
			Project int `json:"projectID"`
			File    int `json:"fileID"`
		} `json:"files"`
	}
	for _, f := range z.File {
		if f.Name == "manifest.json" {
			if in, err := f.Open(); err == nil {
				_ = json.NewDecoder(io.LimitReader(in, 4<<20)).Decode(&manifest)
				in.Close()
			}
		}
	}
	if manifest.Minecraft.Version != version || len(manifest.Files) > 600 || len(z.File) > maxPackFiles {
		writeErr(w, 422, "this pack is for another Minecraft version, is too large or has no file list")
		return
	}
	out := filepath.Join(stage, "out")
	mods := filepath.Join(out, "mods")
	if err := os.MkdirAll(mods, 0o755); err != nil {
		writeErr(w, 500, "could not create a staging area")
		return
	}
	rels, skipped := []string{}, []string{}
	cf := s.cfClient()
	budget := int64(maxPackBytes)
	for n, entry := range manifest.Files {
		setProgress("Downloading the modpack", n, len(manifest.Files))
		f, err := cf.File(r.Context(), key, entry.Project, entry.File)
		if err != nil {
			writeErr(w, 502, err.Error())
			return
		}
		// resource packs are for players; some authors only allow website downloads
		if !strings.HasSuffix(f.Name, ".jar") || f.URL == "" {
			skipped = append(skipped, f.Name)
			continue
		}
		if err := cf.Download(r.Context(), f, mods); err != nil {
			writeErr(w, 422, f.Name+": "+err.Error())
			return
		}
		if budget -= f.Size; budget < 0 {
			writeErr(w, 422, "the pack is too large")
			return
		}
		rels = append(rels, "mods/"+f.Name)
	}
	prefix := manifest.Overrides + "/"
	for _, f := range z.File {
		rel, ok := strings.CutPrefix(f.Name, prefix)
		if !ok || !packPath(rel) || strings.HasSuffix(f.Name, "/") || f.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		// a file that is already staged is left as it is
		if _, err := os.Lstat(filepath.Join(out, rel)); err == nil {
			continue
		}
		if err := unzipEntry(f, filepath.Join(out, rel), &budget); err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		rels = append(rels, rel)
	}
	backup, ok := s.safetyBackup(w, r, i)
	if !ok {
		return
	}
	added, addedRel := []string{}, []string{}
	for _, rel := range rels {
		dst, err := mc.SafeJoin(i.Dir, rel)
		leftover := false
		if err == nil {
			if _, statErr := os.Lstat(dst); statErr == nil {
				continue
			}
			leftover, err = copyNew(filepath.Join(out, rel), dst)
		}
		if err != nil {
			left := rollbackAdded(added, addedRel)
			if leftover {
				left = append(left, rel)
			}
			writeErr(w, 500, rollbackMessage(rel, left))
			return
		}
		added, addedRel = append(added, dst), append(addedRel, rel)
	}
	s.Audit.Log(c.User, "mods.install", i.ID, "ok", "CurseForge modpack "+strconv.Itoa(id)+", safety backup "+backup)
	note := strconv.Itoa(len(added)) + " modpack files"
	if len(skipped) > 0 {
		note += "; add these by hand if the server needs them: " + strings.Join(skipped, ", ")
	}
	writeJSON(w, 201, map[string]any{"files": []string{note}, "preInstallBackup": backup})
}
