package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mcpanel/internal/config"
	"mcpanel/internal/mc"
)

// Registries hold the item, creative tab, enchantment, effect and potion data
// of one server. The export zip made by the client mod is the full source; the
// game's own jar and mod files are the fallback for items and 1.21+ enchantments.

type regCacheEntry struct {
	key string
	reg *mc.Registry
}

var (
	regMu    sync.Mutex
	regCache = map[string]regCacheEntry{}
)

func (s *Server) regBase(i config.Instance) (string, error) {
	if i.ID == "" || i.ID == "." || i.ID == ".." || strings.ContainsAny(i.ID, `/\`) {
		return "", errors.New("invalid server id")
	}
	return filepath.Join(s.Cfg.DataDir, "registries", i.ID), nil
}

func regSummary(r *mc.Registry) map[string]any {
	missing := len(r.MissingIcons)
	return map[string]any{
		"source": r.Source, "print": r.Print, "mcVersion": r.MCVersion, "loader": r.Loader, "dataVersion": r.DataVersion,
		"items": len(r.Items), "tabs": len(r.Tabs), "enchantments": len(r.Enchantments), "effects": len(r.Effects),
		"potions": len(r.Potions), "missingIcons": missing, "notes": r.Notes,
	}
}

// loadRegistry returns the registry for a server: its uploaded export if there
// is a current one, otherwise what can be read from the game files. Nothing is
// guessed; sections that cannot be read stay empty and Notes says why.
func (s *Server) loadRegistry(ctx context.Context, i config.Instance) (*mc.Registry, error) {
	version := i.MCVersion
	loader := i.Loader
	if d, err := s.detection(i); err == nil {
		if d.MinecraftVersion != "" {
			version = d.MinecraftVersion
		}
		if d.Loader != "" {
			loader = d.Loader
		}
	}
	base, err := s.regBase(i)
	if err != nil {
		return nil, err
	}
	var exportKey, staleNote string
	if st, err := os.Stat(filepath.Join(base, "registry.json")); err == nil {
		exportKey = fmt.Sprintf("export:%d:%d", st.ModTime().UnixNano(), st.Size())
		regMu.Lock()
		c := regCache[i.ID]
		regMu.Unlock()
		if c.reg != nil && c.key == exportKey {
			if version == "" || c.reg.MCVersion == version {
				return c.reg, nil
			}
		}
		if b, err := os.ReadFile(filepath.Join(base, "registry.json")); err == nil {
			var reg mc.Registry
			if json.Unmarshal(b, &reg) == nil && reg.Source == "export" && len(reg.Items) > 0 {
				if version == "" || reg.MCVersion == version {
					regMu.Lock()
					mc.CapEffects(&reg)
					regCache[i.ID] = regCacheEntry{exportKey, &reg}
					regMu.Unlock()
					return &reg, nil
				}
				staleNote = fmt.Sprintf("The uploaded export was made for Minecraft %s, but this server runs %s, so it is not used. Upload a new export made on this server.", reg.MCVersion, version)
			}
		}
	}
	archives := s.gameArchives(ctx, i)
	key := "files:" + version + ":" + loader + ":" + archivesPrint(archives)
	regMu.Lock()
	c := regCache[i.ID]
	regMu.Unlock()
	if c.reg != nil && c.key == key && staleNote == "" {
		return c.reg, nil
	}
	reg := mc.ScanGameData(archives)
	reg.MCVersion, reg.Loader = version, loader
	mc.AddVanillaFallback(reg)
	if len(reg.Items) == 0 {
		reg.Notes = append([]string{"The game files are not available yet."}, reg.Notes...)
	}
	if staleNote != "" {
		reg.Notes = append([]string{staleNote}, reg.Notes...)
	}
	regMu.Lock()
	regCache[i.ID] = regCacheEntry{key, reg}
	regMu.Unlock()
	return reg, nil
}

// registryGet serves the full registry to the inventory page.
func (s *Server) registryGet(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	reg, err := s.loadRegistry(r.Context(), *i)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	writeJSON(w, 200, reg)
}

// registryIcon serves one item picture from the uploaded export.
func (s *Server) registryIcon(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	key := r.PathValue("key")
	if !mc.ValidIconKey(key) {
		writeErr(w, 404, "not found")
		return
	}
	base, err := s.regBase(*i)
	if err != nil {
		writeErr(w, 404, "not found")
		return
	}
	b, err := os.ReadFile(filepath.Join(base, "icons", key+".png"))
	if err != nil {
		writeErr(w, 404, "not found")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.WriteHeader(200)
	w.Write(b)
}

// registryUpload accepts the zip made by the client export mod.
func (s *Server) registryUpload(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	base, err := s.regBase(*i)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "multipart/form-data" {
		writeErr(w, 415, "upload the export zip as a file")
		return
	}
	// The server-wide 30 second read limit is too short for a large export.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(10 * time.Minute))
	r.Body = http.MaxBytesReader(w, r.Body, mc.MaxExportZip+1<<20)
	mr, err := r.MultipartReader()
	if err != nil {
		writeErr(w, 400, "invalid upload")
		return
	}
	regDir := filepath.Join(s.Cfg.DataDir, "registries")
	if err := os.MkdirAll(regDir, 0o750); err != nil {
		writeErr(w, 500, "could not store the export")
		return
	}
	tmpFile, err := os.CreateTemp(regDir, "upload-*.zip")
	if err != nil {
		writeErr(w, 500, "could not store the export")
		return
	}
	tmpName := tmpFile.Name()
	defer os.Remove(tmpName)
	got := false
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			tmpFile.Close()
			writeErr(w, 400, "invalid upload")
			return
		}
		if part.FormName() != "file" || part.FileName() == "" || got {
			part.Close()
			tmpFile.Close()
			writeErr(w, 400, "send exactly one zip file in the file field")
			return
		}
		n, err := io.Copy(tmpFile, io.LimitReader(part, mc.MaxExportZip+1))
		part.Close()
		if err != nil {
			tmpFile.Close()
			writeErr(w, 400, "the upload was interrupted")
			return
		}
		if n > mc.MaxExportZip {
			tmpFile.Close()
			writeErr(w, 413, "the export zip is larger than 48 MB")
			return
		}
		if n == 0 {
			tmpFile.Close()
			writeErr(w, 400, "the uploaded file is empty")
			return
		}
		got = true
	}
	if err := tmpFile.Close(); err != nil || !got {
		writeErr(w, 400, "the uploaded file is missing")
		return
	}
	version := i.MCVersion
	if d, derr := s.detection(*i); derr == nil && d.MinecraftVersion != "" {
		version = d.MinecraftVersion
	}
	if version == "" {
		writeErr(w, 422, "could not tell this server's Minecraft version, so the export cannot be checked")
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	tmpDir, err := os.MkdirTemp(regDir, "extract-*")
	if err != nil {
		writeErr(w, 500, "could not store the export")
		return
	}
	defer os.RemoveAll(tmpDir)
	reg, err := mc.ExtractExportZip(tmpName, tmpDir, version, "")
	if err != nil {
		s.Audit.Log(c.User, "registry.upload", i.ID, "denied", err.Error())
		writeErr(w, 422, err.Error())
		return
	}
	// Swap the new export in; the previous one is kept until the swap worked.
	old := ""
	if _, err := os.Stat(base); err == nil {
		old = base + ".old-" + fmt.Sprint(time.Now().UnixNano())
		if err := os.Rename(base, old); err != nil {
			writeErr(w, 500, "could not replace the previous export")
			return
		}
	}
	if err := os.Rename(tmpDir, base); err != nil {
		if old != "" {
			os.Rename(old, base)
		}
		writeErr(w, 500, "could not store the export")
		return
	}
	if old != "" {
		os.RemoveAll(old)
	}
	regMu.Lock()
	delete(regCache, i.ID)
	regMu.Unlock()
	s.Audit.Log(c.User, "registry.upload", i.ID, "ok", fmt.Sprintf("%d items, %d enchantments, %d effects, %d potions", len(reg.Items), len(reg.Enchantments), len(reg.Effects), len(reg.Potions)))
	out := regSummary(reg)
	out["ok"] = true
	writeJSON(w, 200, out)
}

// registryDelete removes the uploaded export; the panel falls back to the game files.
func (s *Server) registryDelete(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	base, err := s.regBase(*i)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if err := os.RemoveAll(base); err != nil {
		writeErr(w, 500, "could not remove the export")
		return
	}
	regMu.Lock()
	delete(regCache, i.ID)
	regMu.Unlock()
	s.Audit.Log(c.User, "registry.remove", i.ID, "ok", "uploaded export removed")
	w.WriteHeader(204)
}
