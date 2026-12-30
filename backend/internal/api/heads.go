package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	sessionAPI = "https://sessionserver.mojang.com/session/minecraft/profile/"
	skinPrefix = "https://textures.minecraft.net/texture/"
	headUUID   = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// head serves a player's face, fetched from Mojang and kept for a day. Offline-mode
// players have no Mojang skin and get 404; the page then shows no picture.
func (s *Server) head(w http.ResponseWriter, r *http.Request, _ ctx) {
	if s.inst(w, r) == nil {
		return
	}
	id := strings.ToLower(strings.ReplaceAll(r.PathValue("uuid"), "-", ""))
	// Random (version 4) ids are Mojang accounts; nothing else is looked up.
	if !headUUID.MatchString(id) || id[12] != '4' {
		writeErr(w, 404, "no skin")
		return
	}
	dir := filepath.Join(s.Cfg.DataDir, "heads")
	p := filepath.Join(dir, id+".png")
	st, err := os.Stat(p)
	if err != nil || time.Since(st.ModTime()) > 24*time.Hour {
		b, ferr := s.fetchHead(r.Context(), id)
		if ferr == nil {
			if os.MkdirAll(dir, 0o750) == nil {
				_ = os.WriteFile(p, b, 0o640)
			}
		} else if err != nil {
			writeErr(w, 404, "no skin")
			return
		}
	}
	b, err := os.ReadFile(p)
	if err != nil {
		writeErr(w, 404, "no skin")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(b)
}

func (s *Server) fetchHead(c context.Context, id string) ([]byte, error) {
	var profile struct {
		Properties []struct{ Name, Value string }
	}
	if err := getJSON(c, s.Cfg.UserAgent, sessionAPI+url.PathEscape(id), &profile); err != nil {
		return nil, err
	}
	for _, pr := range profile.Properties {
		if pr.Name != "textures" {
			continue
		}
		var t struct {
			Textures struct{ SKIN struct{ URL string } }
		}
		raw, err := base64.StdEncoding.DecodeString(pr.Value)
		if err != nil || json.Unmarshal(raw, &t) != nil {
			break
		}
		link := strings.Replace(t.Textures.SKIN.URL, "http://", "https://", 1)
		if !strings.HasPrefix(link, skinPrefix) {
			break
		}
		skin, err := fetch(c, s.Cfg.UserAgent, link, 64<<10)
		if err != nil {
			return nil, err
		}
		return skinFace(skin)
	}
	return nil, errors.New("no skin")
}

// skinFace cuts the 8x8 face out of a skin and puts the hat layer over it.
func skinFace(skin []byte) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(skin))
	if err != nil || cfg.Width != 64 || (cfg.Height != 64 && cfg.Height != 32) {
		return nil, errors.New("not a skin")
	}
	img, err := png.Decode(bytes.NewReader(skin))
	if err != nil {
		return nil, err
	}
	out := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	draw.Draw(out, out.Bounds(), img, image.Pt(8, 8), draw.Src)
	// Old 64x32 skins often have a solid hat area, which would cover the face.
	if cfg.Height == 64 {
		draw.Draw(out, out.Bounds(), img, image.Pt(40, 8), draw.Over)
	}
	var b bytes.Buffer
	err = png.Encode(&b, out)
	return b.Bytes(), err
}
