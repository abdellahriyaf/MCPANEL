package api

import (
	"errors"
	"io"
	"io/fs"
	"path/filepath"
	"syscall"
)

// diskReserve is left free so a large transfer cannot stop the running game
// server from saving its world.
var diskReserve int64 = 1 << 30

var errDiskFull = errors.New("not enough free disk space")

// roomFor reports whether need bytes fit on the disk holding path, above the reserve.
// An unreadable disk counts as full.
func roomFor(path string, need int64) bool {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return false
	}
	return int64(st.Bavail)*int64(st.Bsize)-diskReserve >= need
}

// guardedWriter rechecks free space while writing, which also covers uploads
// running at the same time.
type guardedWriter struct {
	w       io.Writer
	dir     string
	pending int64
}

func (g *guardedWriter) Write(p []byte) (int, error) {
	if g.pending <= 0 {
		if !roomFor(g.dir, 64<<20) {
			return 0, errDiskFull
		}
		g.pending = 64 << 20
	}
	g.pending -= int64(len(p))
	return g.w.Write(p)
}

func folderSize(dir string) (total int64) {
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
			}
		}
		return nil
	})
	return total
}
