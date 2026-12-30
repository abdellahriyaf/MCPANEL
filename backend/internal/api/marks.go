package api

// The owner's own map marks, kept in <dataDir>/marks.json.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"mcpanel/internal/mc"
)

type mark struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Dim     string `json:"dim"`
	X       int    `json:"x"`
	Z       int    `json:"z"`
	Y       *int   `json:"y,omitempty"` // optional; marks saved before it have none
	Name    string `json:"name"`
	Comment string `json:"comment"`
}

const maxMarks = 500

var (
	markMu    sync.Mutex
	markKinds = []string{"pin", "home", "bed", "portal", "spawner", "villager", "blaze", "skeleton", "zombie", "spider", "cave_spider", "pillager"}
)

func (m *mark) valid() bool {
	m.Name = strings.TrimSpace(m.Name)
	const edge = 30_000_000
	return slices.Contains(markKinds, m.Kind) && slices.Contains([]string{"overworld", "nether", "end"}, m.Dim) &&
		m.X >= -edge && m.X <= edge && m.Z >= -edge && m.Z <= edge && (m.Y == nil || *m.Y >= mc.MinLevel && *m.Y <= mc.MaxLevel) &&
		m.Name != "" && utf8.RuneCountInString(m.Name) <= 60 && utf8.RuneCountInString(m.Comment) <= 500
}

func (s *Server) marks(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req struct {
		Mark   *mark  `json:"mark"`
		Delete string `json:"delete"`
	}
	if r.Method == http.MethodPost && !decode(w, r, &req) {
		return
	}
	markMu.Lock()
	defer markMu.Unlock()
	path := filepath.Join(s.Cfg.DataDir, "marks.json")
	all := map[string][]mark{}
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &all)
	}
	// A damaged file is reported, never overwritten.
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		writeErr(w, 500, "the saved marks cannot be read")
		return
	}
	list := all[i.ID]
	if list == nil {
		list = []mark{}
	}
	if r.Method == http.MethodPost {
		switch {
		case req.Delete != "":
			list = slices.DeleteFunc(list, func(m mark) bool { return m.ID == req.Delete })
		case req.Mark != nil && req.Mark.valid():
			n := slices.IndexFunc(list, func(m mark) bool { return m.ID == req.Mark.ID })
			if n >= 0 {
				list[n] = *req.Mark
			} else if len(list) < maxMarks {
				id := make([]byte, 8)
				_, _ = rand.Read(id)
				req.Mark.ID = hex.EncodeToString(id)
				list = append(list, *req.Mark)
			} else {
				writeErr(w, 409, "too many marks")
				return
			}
		default:
			writeErr(w, 400, "a mark needs a name, a type and valid coordinates")
			return
		}
		all[i.ID] = list
		b, err = json.Marshal(all)
		if err == nil {
			err = os.WriteFile(path+".tmp", b, 0o600)
		}
		if err == nil {
			err = os.Rename(path+".tmp", path)
		}
		if err != nil {
			writeErr(w, 500, "the mark could not be saved")
			return
		}
	}
	writeJSON(w, 200, map[string]any{"marks": list})
}
