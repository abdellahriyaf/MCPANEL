package api

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/color"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"mcpanel/internal/config"
	"mcpanel/internal/mc"
)

type artSet struct {
	print  string // changes when the archives change
	set    *mc.TextureSet
	colors map[string]color.NRGBA
}

var (
	artMu     sync.Mutex
	artCache  = map[string]*artSet{}
	artFailed = map[string]time.Time{} // game jar downloads that did not work
)

// clientJar fetches the official game jar once per version; it holds the vanilla textures.
func (s *Server) clientJar(c context.Context, version string) (string, error) {
	p := filepath.Join(s.Cfg.DataDir, "textures", "client-"+url.PathEscape(version)+".jar")
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	if s.Cfg.Dev || version == "" || time.Since(artFailed[version]) < 10*time.Minute {
		return "", errors.New("game textures not available")
	}
	artFailed[version] = time.Now()
	var list mojangVersions
	if err := getJSON(c, s.Cfg.UserAgent, mojangList, &list); err != nil {
		return "", err
	}
	var info struct {
		Downloads struct{ Client struct{ URL, SHA1 string } }
	}
	for _, v := range list.Versions {
		if v.ID == version {
			if err := getJSON(c, s.Cfg.UserAgent, v.URL, &info); err != nil {
				return "", err
			}
		}
	}
	if info.Downloads.Client.URL == "" {
		return "", errors.New("unknown version")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return "", err
	}
	// The game jar is large, so stream it to disk instead of holding it in memory.
	h := sha1.New()
	tmp, _, err := fetchToFile(c, s.Cfg.UserAgent, info.Downloads.Client.URL, filepath.Dir(p), 64<<20, h)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	if sum := h.Sum(nil); !strings.EqualFold(hex.EncodeToString(sum), info.Downloads.Client.SHA1) {
		return "", errors.New("checksum does not match")
	}
	if err := os.Chmod(tmp, 0o640); err != nil {
		return "", err
	}
	delete(artFailed, version)
	return p, os.Rename(tmp, p)
}

// gameArchives lists a server's game files: the game first, then mods, then
// resource and data packs. It is not locked; callers take their own lock.
func (s *Server) gameArchives(c context.Context, i config.Instance) []string {
	archives := []string{}
	// The configured version is often empty; use the detected one, like the rest of the panel.
	if d, err := s.detection(i); err == nil && d.MinecraftVersion != "" {
		i.MCVersion = d.MinecraftVersion
	}
	if jar, err := s.clientJar(c, i.MCVersion); err == nil {
		archives = append(archives, jar)
	} else if !s.Cfg.Dev {
		log.Printf("textures: %s %s: %v", i.ID, i.MCVersion, err)
	}
	world := "world"
	if p, err := mc.ReadProperties(i.Dir); err == nil && p["level-name"] != "" {
		world = p["level-name"]
	}
	for _, sub := range []string{"mods", "resourcepacks", world + "/datapacks"} {
		dir, err := mc.SafeJoin(i.Dir, sub)
		if err != nil {
			continue
		}
		entries, _ := os.ReadDir(dir)
		for n, e := range entries {
			name := strings.ToLower(e.Name())
			if n < 600 && e.Type().IsRegular() && (strings.HasSuffix(name, ".jar") || strings.HasSuffix(name, ".zip")) {
				archives = append(archives, filepath.Join(dir, e.Name()))
			}
		}
	}
	if pack, err := mc.SafeJoin(i.Dir, world+"/resources.zip"); err == nil {
		archives = append(archives, pack)
	}
	return archives
}

func archivesPrint(archives []string) string {
	h := sha256.New()
	for _, p := range archives {
		if st, err := os.Stat(p); err == nil {
			fmt.Fprintln(h, p, st.Size(), st.ModTime().UnixNano())
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// art loads a server's textures: the game first, then mods, then resource and data packs.
func (s *Server) art(c context.Context, i config.Instance) *artSet {
	artMu.Lock()
	defer artMu.Unlock()
	archives := s.gameArchives(c, i)
	print := archivesPrint(archives)
	if a := artCache[i.ID]; a != nil && a.print == print {
		return a
	}
	set := mc.LoadTextures(archives)
	a := &artSet{print: print, set: set, colors: set.BlockColors()}
	artCache = map[string]*artSet{i.ID: a} // one server's pictures in memory at a time
	return a
}
