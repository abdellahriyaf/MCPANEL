package api

// Builds item pictures from the official game jar (by configured version) and the server's mod jars.

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	assetRe   = regexp.MustCompile(`^assets/([a-z0-9_-]+)/textures/(item|block|mob_effect)/([a-z0-9_]+)\.png$`)
	assetMu   sync.Mutex
	assetDone = map[string]bool{} // jars already read since the panel started
)

// extractPictures saves vanilla pictures as name.png and mod pictures as mod.name.png.
// It never overwrites, so pictures supplied by the owner win.
func extractPictures(z *zip.Reader, dir string) {
	for _, kind := range []string{"item", "block", "mob_effect"} {
		for _, f := range z.File {
			m := assetRe.FindStringSubmatch(f.Name)
			if m == nil || m[2] != kind || f.UncompressedSize64 > 256<<10 {
				continue
			}
			name := m[3]
			if kind == "block" {
				name = strings.TrimSuffix(strings.TrimSuffix(name, "_side"), "_front")
			}
			if kind == "mob_effect" {
				if m[1] != "minecraft" {
					continue
				}
				name = "effect." + name
			} else if m[1] != "minecraft" {
				name = m[1] + "." + name
			}
			r, err := f.Open()
			if err != nil {
				continue
			}
			b, err := io.ReadAll(io.LimitReader(r, 256<<10))
			r.Close()
			out, e := os.OpenFile(filepath.Join(dir, name+".png"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
			if e != nil {
				continue
			}
			if err == nil {
				_, err = out.Write(b)
			}
			out.Close()
			if err != nil {
				os.Remove(out.Name())
			}
		}
	}
}

func download(url string, v any) ([]byte, error) {
	res, err := (&http.Client{Timeout: 2 * time.Minute}).Get(url)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("download: %s", res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 100<<20))
	if err == nil && v != nil {
		err = json.Unmarshal(b, v)
	}
	return b, err
}

// downloadFile streams a large file into a temporary file in dir and returns its path.
func downloadFile(address, dir string, limit int64) (string, error) {
	res, err := (&http.Client{Timeout: 2 * time.Minute}).Get(address)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("download: %s", res.Status)
	}
	f, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	fail := func(err error) (string, error) {
		_ = f.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(res.Body, limit+1))
	if err != nil {
		return fail(err)
	}
	if n > limit {
		return fail(errors.New("download: file is too large"))
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

func vanillaPictures(version, dir string, mods []*zip.Reader) error {
	var list struct {
		Versions []struct{ ID, URL string }
	}
	if _, err := download(pictureManifest, &list); err != nil {
		return err
	}
	for _, v := range list.Versions {
		if v.ID != version {
			continue
		}
		var info struct {
			Downloads struct{ Client struct{ URL string } }
		}
		if _, err := download(v.URL, &info); err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return err
		}
		jar, err := downloadFile(info.Downloads.Client.URL, dir, 100<<20)
		if err != nil {
			return err
		}
		defer os.Remove(jar)
		f, err := os.Open(jar)
		if err != nil {
			return err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return err
		}
		z, err := zip.NewReader(f, st.Size())
		if err != nil {
			return err
		}
		extractPictures(z, dir)
		out := filepath.Join(filepath.Dir(dir), "rendered")
		if err := os.MkdirAll(out, 0o750); err != nil {
			return err
		}
		log.Printf("item pictures: drew %d items", renderAll(out, append([]*zip.Reader{z}, mods...)...))
		return nil
	}
	return fmt.Errorf("unknown version %q", version)
}

// buildPictures runs in the background; only one run at a time.
func (s *Server) buildPictures() {
	if s.Cfg.Dev || !assetMu.TryLock() {
		return
	}
	go func() {
		defer assetMu.Unlock()
		dir := filepath.Join(s.Cfg.DataDir, "items")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			log.Print("item pictures: ", err)
			return
		}
		if err := s.buildFallback(); err != nil {
			log.Print("item pictures: latest release: ", err)
		}
		for _, i := range s.instances() {
			jars, _ := filepath.Glob(filepath.Join(i.Dir, "mods", "*.jar"))
			var mods []*zip.Reader
			var opened []*zip.ReadCloser
			state := ""
			for _, j := range jars {
				st, err := os.Lstat(j)
				if err != nil || !st.Mode().IsRegular() {
					continue
				}
				if z, err := zip.OpenReader(j); err == nil {
					opened, mods = append(opened, z), append(mods, &z.Reader)
					extractPictures(&z.Reader, dir) // flat fallback for unusual models
					state += fmt.Sprint(j, st.Size(), st.ModTime())
				}
			}
			version := i.MCVersion
			if d, err := s.detection(i); err == nil && d.MinecraftVersion != "" {
				version = d.MinecraftVersion
			}
			if version == "" {
				log.Printf("item pictures: no Minecraft version found for server %q", i.ID)
			}
			if key := "version " + version + state; version != "" && !assetDone[key] {
				assetDone[key] = true // one attempt per start
				if err := vanillaPictures(version, dir, mods); err != nil {
					log.Print("item pictures: ", err)
					delete(assetDone, key) // try again next time
				} else {
					log.Print("item pictures: ready for ", version)
				}
			}
			for _, z := range opened {
				z.Close()
			}
		}
	}()
}
