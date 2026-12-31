package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"mcpanel/internal/auth"
	"mcpanel/internal/config"
	"mcpanel/internal/mc"
)

// Deleted worlds, files, leftover folders and servers are kept for seven days.
//
// The data moves (by rename, never by copy) to a ".mcpanel-trash" folder beside the
// server folder, so restoring a backup does not remove it. The records live in the
// panel's private data folder: nothing next to a server decides where a restore goes.

const (
	trashDir    = ".mcpanel-trash"
	trashKeep   = 7 * 24 * time.Hour
	trashFailed = "could not move this to the trash, so nothing was deleted; the panel needs permission to write to this folder and the folder above the server"
)

var (
	trashMu sync.Mutex
	trashID = regexp.MustCompile(`^[A-Za-z0-9_-]{16}$`)
)

type trashItem struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"` // files, world, leftover or server
	Server  string    `json:"server"`
	Name    string    `json:"name"`
	Path    string    `json:"path"` // inside the server folder
	Bytes   int64     `json:"bytes"`
	Deleted time.Time `json:"deletedAt"`
	Expires time.Time `json:"expiresAt"`
	By      string    `json:"by"`

	// Kept in the record only, never sent to the browser.
	Root   string           `json:"-"`
	Origin string           `json:"-"`
	Record *config.Instance `json:"-"`

	dir string // server folder of a files or world item
}

type trashRecord struct {
	trashItem
	Root   string           `json:"root"`
	Origin string           `json:"origin"`
	Record *config.Instance `json:"record,omitempty"`
}

func (s *Server) trashRecordPath(id string) string {
	return filepath.Join(s.Cfg.DataDir, "trash", id+".json")
}

// trashRoot returns a private trash folder, refusing a link or someone else's folder.
func trashRoot(parent string) (string, error) {
	root := filepath.Join(parent, trashDir)
	if err := os.Mkdir(root, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	st, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !st.IsDir() || !ok || int(sys.Uid) != os.Geteuid() || st.Mode().Perm()&0o077 != 0 {
		return "", errors.New("the trash folder is not private to the panel")
	}
	return root, nil
}

// trashMove moves src into the trash. The caller holds the lock that protects src.
func (s *Server) trashMove(src string, it trashItem) (string, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	if _, err := os.Lstat(src); err != nil {
		return "", err
	}
	// A files or world item goes beside its server folder; src may be an open-handle
	// path, so the lasting location is rebuilt from the server folder.
	origin := src
	beside := src
	if it.dir != "" {
		beside = filepath.Clean(it.dir)
		origin = filepath.Join(beside, it.Path)
	}
	root, err := trashRoot(filepath.Dir(beside))
	if err != nil {
		return "", err
	}
	_ = filepath.WalkDir(src, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if st, e := d.Info(); e == nil {
				it.Bytes += st.Size()
			}
		}
		return nil
	})
	it.ID = auth.RandomToken(12)
	it.Deleted = time.Now().UTC()
	it.Expires = it.Deleted.Add(trashKeep)
	b, err := json.Marshal(trashRecord{trashItem: it, Root: root, Origin: origin, Record: it.Record})
	if err != nil {
		return "", err
	}
	// The record is written first, so moved data can never be left without one.
	if err := os.MkdirAll(filepath.Dir(s.trashRecordPath(it.ID)), 0o700); err != nil {
		return "", err
	}
	if err := os.WriteFile(s.trashRecordPath(it.ID), b, 0o600); err != nil {
		return "", err
	}
	entry := filepath.Join(root, it.ID)
	err = os.Mkdir(entry, 0o700)
	if err == nil {
		err = os.Rename(src, filepath.Join(entry, "data"))
	}
	if err != nil {
		_ = os.Remove(entry)
		_ = os.Remove(s.trashRecordPath(it.ID))
		return "", err
	}
	return it.ID, nil
}

func (s *Server) trashRead(id string) (trashItem, bool) {
	var r trashRecord
	if !trashID.MatchString(id) {
		return trashItem{}, false
	}
	b, err := os.ReadFile(s.trashRecordPath(id))
	if err != nil || json.Unmarshal(b, &r) != nil || r.ID != id || filepath.Base(r.Root) != trashDir {
		return trashItem{}, false
	}
	it := r.trashItem
	it.Root, it.Origin, it.Record = r.Root, r.Origin, r.Record
	return it, true
}

// trashForget removes an entry for good. The caller holds trashMu.
func (s *Server) trashForget(it trashItem) error {
	// RemoveAll removes links themselves and never follows them.
	if err := os.RemoveAll(filepath.Join(it.Root, it.ID)); err != nil {
		return err
	}
	return os.Remove(s.trashRecordPath(it.ID))
}

// trashPutBack moves the data back to dst, which must not exist. The caller holds trashMu.
func (s *Server) trashPutBack(it trashItem, dst string) error {
	if _, err := os.Lstat(dst); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("something with that name already exists; rename or delete it first")
	}
	if err := os.Rename(filepath.Join(it.Root, it.ID, "data"), dst); err != nil {
		return errors.New("could not move it back; check the panel's permissions")
	}
	_ = s.trashForget(it)
	return nil
}

func (s *Server) trashUndo(id string) {
	trashMu.Lock()
	defer trashMu.Unlock()
	if it, ok := s.trashRead(id); ok {
		if err := s.trashPutBack(it, it.Origin); err != nil {
			log.Printf("trash %s: undo: %v", id, err)
		}
	}
}

func (s *Server) trashItems() []trashItem {
	out := []trashItem{}
	entries, _ := os.ReadDir(filepath.Join(s.Cfg.DataDir, "trash"))
	for _, e := range entries {
		if it, ok := s.trashRead(strings.TrimSuffix(e.Name(), ".json")); ok {
			out = append(out, it)
		}
	}
	slices.SortFunc(out, func(a, b trashItem) int { return b.Deleted.Compare(a.Deleted) })
	return out
}

func (s *Server) purgeTrash(now time.Time) {
	trashMu.Lock()
	defer trashMu.Unlock()
	for _, it := range s.trashItems() {
		if now.Before(it.Expires) {
			continue
		}
		if err := s.trashForget(it); err != nil {
			log.Printf("trash %s: could not remove: %v", it.ID, err)
			continue
		}
		s.Audit.Log("system", "trash.expire", it.Server, "ok", it.ID+" "+it.Name)
	}
}

// RunTrash removes entries older than seven days, at start and then hourly.
func (s *Server) RunTrash(c context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		s.purgeTrash(time.Now())
		select {
		case <-c.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) trashList(w http.ResponseWriter, _ *http.Request, _ ctx) {
	trashMu.Lock()
	defer trashMu.Unlock()
	writeJSON(w, 200, s.trashItems())
}

// trashRequest checks the confirmation and finds the entry.
func (s *Server) trashRequest(w http.ResponseWriter, r *http.Request, action string) (trashItem, bool) {
	var req struct {
		Confirm bool `json:"confirm"`
	}
	if !decode(w, r, &req) {
		return trashItem{}, false
	}
	it, ok := s.trashRead(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "not in the trash")
		return it, false
	}
	if !req.Confirm {
		confirmNeeded(w, action)
		return it, false
	}
	return it, true
}

func (s *Server) trashDelete(w http.ResponseWriter, r *http.Request, c ctx) {
	it, ok := s.trashRequest(w, r, "trash.delete")
	if !ok {
		return
	}
	trashMu.Lock()
	defer trashMu.Unlock()
	if err := s.trashForget(it); err != nil {
		writeErr(w, 500, "some files could not be deleted")
		return
	}
	s.Audit.Log(c.User, "trash.delete", it.Server, "ok", it.ID+" "+it.Name)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) trashRestore(w http.ResponseWriter, r *http.Request, c ctx) {
	it, ok := s.trashRequest(w, r, "trash.restore")
	if !ok {
		return
	}
	var err error
	switch it.Kind {
	case "files", "world":
		var inst *config.Instance
		for _, x := range s.instances() {
			if x.ID == it.Server && filepath.Join(x.Dir, it.Path) == it.Origin {
				inst = &x
				break
			}
		}
		if inst == nil {
			writeErr(w, 409, "restore the server first; its folder is not listed")
			return
		}
		unlock := s.busy(w, inst.ID)
		if unlock == nil {
			return
		}
		defer unlock()
		if st := s.statusOf(r, *inst); !stopped(st.State) {
			writeErr(w, 409, "stop the server before restoring")
			return
		}
		trashMu.Lock()
		defer trashMu.Unlock()
		// The folder is opened inside the server folder, so a link cannot lead outside.
		dir, st, openErr := mc.OpenInside(inst.Dir, "./"+strings.TrimPrefix(filepath.Dir(filepath.Clean("/"+it.Path)), "/"), os.O_RDONLY)
		if openErr != nil {
			writeErr(w, 409, "its folder no longer exists; restore that folder first")
			return
		}
		defer dir.Close()
		if !st.IsDir() {
			writeErr(w, 409, "its folder no longer exists; restore that folder first")
			return
		}
		err = s.trashPutBack(it, dir.Name()+"/"+filepath.Base(it.Path))
	case "leftover", "server":
		unlock := s.busyData(w)
		if unlock == nil {
			return
		}
		defer unlock()
		s.imu.Lock()
		defer s.imu.Unlock()
		trashMu.Lock()
		defer trashMu.Unlock()
		root := s.Cfg.InstancesRoot
		if root == "" || filepath.Dir(it.Origin) != filepath.Clean(root) {
			writeErr(w, 409, "the servers folder has changed; this cannot be restored")
			return
		}
		if it.Kind == "leftover" {
			err = s.trashPutBack(it, it.Origin)
			break
		}
		next := s.managed
		if it.Record == nil || config.ValidateInstance(*it.Record) != nil || it.Record.Dir != it.Origin {
			writeErr(w, 409, "the saved server details are not usable")
			return
		}
		next = append(slices.Clone(next), *it.Record)
		if validateServerUniqueness(s.Cfg.Instances, next) != nil {
			writeErr(w, 409, "another server now uses its name or folder; remove that one first")
			return
		}
		if err = s.trashPutBack(it, it.Origin); err != nil {
			break
		}
		if saveErr := s.saveManaged(next); saveErr != nil {
			writeErr(w, 500, "the files are back but the server could not be listed; see Cleanup")
			return
		}
		s.managed = next
	default:
		writeErr(w, 409, "unknown kind of entry")
		return
	}
	if err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	s.Audit.Log(c.User, "trash.restore", it.Server, "ok", it.ID+" "+it.Name)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
