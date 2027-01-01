package api

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"mcpanel/internal/config"
	"mcpanel/internal/mc"
)

const (
	maxPackFiles = 50000
	maxPackBytes = 4 << 30
)

// packFolders are the only folders a modpack may write into.
var packFolders = map[string]bool{"mods": true, "config": true, "defaultconfigs": true, "kubejs": true, "scripts": true, "datapacks": true}

// safeRel accepts a clean relative path that cannot leave its root.
func safeRel(p string) bool {
	return p != "" && p == path.Clean(p) && filepath.IsLocal(p) && !strings.ContainsAny(p, "\\\x00")
}

func packPath(p string) bool {
	first, rest, _ := strings.Cut(p, "/")
	return safeRel(p) && packFolders[first] && rest != ""
}

// unzipEntry writes one zip entry to a new file, counting it against budget.
func unzipEntry(f *zip.File, dst string, budget *int64) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(in, *budget+1))
	*budget -= n
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && *budget < 0 {
		err = errors.New("the archive unpacks to too much data")
	}
	return err
}

// unpackWorld extracts the folder of the zip that holds level.dat into dst, which must be new.
func unpackWorld(archive, dst string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return errors.New("the map is not a readable zip")
	}
	defer z.Close()
	root, found := "", false
	for _, f := range z.File {
		if path.Base(f.Name) == "level.dat" {
			dir := strings.TrimSuffix(f.Name, "level.dat")
			if !found || len(dir) < len(root) {
				root, found = dir, true
			}
		}
	}
	if !found || len(z.File) > maxPackFiles {
		return errors.New("this zip does not contain a usable world")
	}
	if err := os.Mkdir(dst, 0o755); err != nil {
		return errors.New("a world with this name already exists")
	}
	budget := int64(maxPackBytes)
	for _, f := range z.File {
		rel, ok := strings.CutPrefix(f.Name, root)
		if !ok || rel == "" || strings.HasSuffix(rel, "/") || f.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		if !safeRel(rel) {
			err = errors.New("the zip contains an unsafe path")
		} else {
			err = unzipEntry(f, filepath.Join(dst, rel), &budget)
		}
		if err != nil {
			_ = os.RemoveAll(dst)
			return err
		}
	}
	return nil
}

// safetyBackup takes the pre-install snapshot and writes the error response itself.
func (s *Server) safetyBackup(w http.ResponseWriter, r *http.Request, i config.Instance) (string, bool) {
	client, err := s.resticClient()
	if err != nil {
		writeErr(w, 503, "this needs configured Restic backups")
		return "", false
	}
	release, err := s.repoLock(r.Context(), false, false)
	if err != nil {
		writeErr(w, 409, errRepoBusy.Error())
		return "", false
	}
	defer release()
	c, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Hour)
	defer cancel()
	setProgress("Making the safety backup", 0, 0)
	defer setProgress("", 0, 0)
	pre, err := client.Backup(c, i.Dir, append(serverTags(i), "pre-mod-install")...)
	if err != nil {
		writeErr(w, 502, "could not create the safety backup; nothing was installed")
		return "", false
	}
	_ = s.Store.RecordBackup(i.ID, pre.Snapshot.ID, pre.Snapshot, pre.Snapshot.Time)
	if !stopped(s.statusOf(r, i).State) {
		writeErr(w, 409, "the server was started meanwhile; nothing was installed")
		return "", false
	}
	return pre.Snapshot.ShortID, true
}

type packIndex struct {
	Deps  map[string]string `json:"dependencies"`
	Files []struct {
		Path      string            `json:"path"`
		Hashes    map[string]string `json:"hashes"`
		Env       map[string]string `json:"env"`
		Downloads []string          `json:"downloads"`
	} `json:"files"`
}

// modpackInstall adds the server side of a Modrinth modpack. It never replaces existing files.
func (s *Server) modpackInstall(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	if c.Role != "owner" {
		writeErr(w, 403, "installation is restricted to the owner")
		return
	}
	var req struct {
		Project string `json:"project"`
		Version string `json:"version"`
		Confirm bool   `json:"confirm"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !req.Confirm {
		confirmNeeded(w, "mods.install")
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if !stopped(s.statusOf(r, *i).State) {
		writeErr(w, 409, "stop the server before installing a modpack")
		return
	}
	mcVersion, loader, dir, ok := s.catalogTarget(*i, "modpack")
	if !ok || dir != "mods" {
		writeErr(w, 422, "modpacks need a modded server with a known Minecraft version")
		return
	}
	stage, err := os.MkdirTemp(s.Cfg.DataDir, ".pack-stage-")
	if err != nil {
		writeErr(w, 500, "could not create a staging area")
		return
	}
	defer os.RemoveAll(stage)
	staged, skipped, err := s.stagePack(r.Context(), req.Project, req.Version, mcVersion, loader, stage)
	if err != nil {
		writeErr(w, 422, err.Error())
		return
	}
	backup, ok := s.safetyBackup(w, r, *i)
	if !ok {
		return
	}
	added, addedRel, kept := []string{}, []string{}, 0
	for _, rel := range staged {
		target := rel
		if rest, isData := strings.CutPrefix(rel, "datapacks/"); isData {
			target = path.Join(filepath.ToSlash(datapackDir(i.Dir)), rest)
		}
		dst, err := mc.SafeJoin(i.Dir, target)
		leftover := false
		if err == nil {
			if _, statErr := os.Lstat(dst); statErr == nil {
				kept++
				continue
			}
			leftover, err = copyNew(filepath.Join(stage, "out", rel), dst)
		}
		if err != nil {
			left := rollbackAdded(added, addedRel)
			if leftover {
				left = append(left, rel)
			}
			detail := "modpack " + req.Project
			if len(left) > 0 {
				detail += "; left behind: " + strings.Join(left, ", ")
			}
			s.Audit.Log(c.User, "mods.install", i.ID, "failed", detail)
			writeErr(w, 500, rollbackMessage(rel, left))
			return
		}
		added, addedRel = append(added, dst), append(addedRel, target)
	}
	s.Audit.Log(c.User, "mods.install", i.ID, "ok", "modpack "+req.Project+" ("+strconv.Itoa(len(added))+" files, safety backup "+backup+")")
	writeJSON(w, 201, map[string]any{"added": len(added), "kept": kept, "skipped": skipped, "preInstallBackup": backup})
}

// rollbackAdded removes files copied by this request. It returns the names of
// files that could not be removed and are left behind, never ignoring that error.
func rollbackAdded(added, names []string) []string {
	left := []string{}
	for i, p := range added {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("pack rollback: could not remove %s: %v", p, err)
			name := p
			if i < len(names) {
				name = names[i]
			}
			left = append(left, name)
		}
	}
	return left
}

// rollbackMessage says plainly which new files were removed and which remain.
func rollbackMessage(rel string, left []string) string {
	if len(left) == 0 {
		return "could not write " + rel + "; the new files were removed"
	}
	return "could not write " + rel + "; these new files were left behind: " + strings.Join(left, ", ")
}

// copyNew copies one new file without replacing an existing one. When a failed
// copy cannot be removed, leftover is true so the caller reports that file too.
func copyNew(src, dst string) (leftover bool, err error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return false, err
	}
	in, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return false, err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		if rerr := os.Remove(dst); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
			log.Printf("pack rollback: could not remove %s: %v", dst, rerr)
			return true, err
		}
	}
	return false, err
}

// stagePack downloads a pack into stage/out and returns the relative paths found there.
func (s *Server) stagePack(c context.Context, project, version, mcVersion, loader, stage string) ([]string, int, error) {
	vs, err := s.Modr.Versions(c, project, mcVersion, loader)
	if err != nil {
		return nil, 0, err
	}
	archive := filepath.Join(stage, "pack.mrpack")
	for _, v := range vs {
		if v.ID != version {
			continue
		}
		for _, f := range v.Files {
			if strings.HasSuffix(f.Filename, ".mrpack") {
				if err := s.Modr.Fetch(c, f.URL, f.Hashes.SHA512, archive); err != nil {
					return nil, 0, err
				}
			}
		}
	}
	z, err := zip.OpenReader(archive)
	if err != nil {
		return nil, 0, errors.New("that version does not fit this server or has no pack file")
	}
	defer z.Close()
	var index packIndex
	for _, f := range z.File {
		if f.Name == "modrinth.index.json" {
			in, err := f.Open()
			if err != nil {
				return nil, 0, err
			}
			err = json.NewDecoder(io.LimitReader(in, 4<<20)).Decode(&index)
			in.Close()
			if err != nil {
				return nil, 0, errors.New("the pack list is damaged")
			}
		}
	}
	if index.Deps["minecraft"] != mcVersion || len(index.Files) > 1000 || len(z.File) > maxPackFiles {
		return nil, 0, errors.New("this pack is for another Minecraft version or is too large")
	}
	out := filepath.Join(stage, "out")
	paths, seen, skipped := []string{}, map[string]bool{}, 0
	budget := int64(maxPackBytes)
	defer setProgress("", 0, 0)
	for n, f := range index.Files {
		setProgress("Downloading the modpack", n, len(index.Files))
		if f.Env["server"] == "unsupported" {
			continue
		}
		if !packPath(f.Path) || seen[f.Path] || len(f.Downloads) == 0 {
			skipped++
			continue
		}
		dst := filepath.Join(out, f.Path)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, 0, err
		}
		if err := s.Modr.Fetch(c, f.Downloads[0], f.Hashes["sha512"], dst); err != nil {
			return nil, 0, errors.New(path.Base(f.Path) + ": " + err.Error())
		}
		st, err := os.Stat(dst)
		if err != nil {
			return nil, 0, err
		}
		if budget -= st.Size(); budget < 0 {
			return nil, 0, errors.New("the pack is too large")
		}
		seen[f.Path] = true
		paths = append(paths, f.Path)
	}
	// server-overrides win over overrides
	for _, prefix := range []string{"server-overrides/", "overrides/"} {
		for _, f := range z.File {
			rel, ok := strings.CutPrefix(f.Name, prefix)
			if !ok || rel == "" || strings.HasSuffix(rel, "/") {
				continue
			}
			if !packPath(rel) || f.Mode()&fs.ModeSymlink != 0 {
				skipped++
				continue
			}
			if seen[rel] {
				continue
			}
			if err := unzipEntry(f, filepath.Join(out, rel), &budget); err != nil {
				return nil, 0, err
			}
			seen[rel] = true
			paths = append(paths, rel)
		}
	}
	return paths, skipped, nil
}
