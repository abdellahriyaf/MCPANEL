package api

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Backups (and clean-up of old ones) take this lock shared; an online upload
// takes it alone, so the files cannot change while they are being copied. It is
// a file lock so that the separate MCP process follows it too.
var errRepoBusy = errors.New("an online upload is running; try again when it has finished")

func (s *Server) repoLock(ctx context.Context, alone, wait bool) (func(), error) {
	f, err := os.OpenFile(filepath.Join(s.Cfg.DataDir, "repo.lock"), os.O_RDONLY|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	how := syscall.LOCK_SH
	if alone {
		how = syscall.LOCK_EX
	}
	for {
		err = syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			f.Close()
			return nil, err
		}
		if !wait {
			f.Close()
			return nil, errRepoBusy
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, errRepoBusy
		case <-time.After(time.Second):
		}
	}
}
