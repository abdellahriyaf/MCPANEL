package api

import (
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// opLocks holds one operation lock per server id, so work on one server does
// not block another server. Work that is not about one server uses opAllServers.
// The same server still runs only one of these operations at a time.
type opLocks struct {
	mu sync.Mutex
	m  map[string]*keyLock
}

type keyLock struct {
	mu   sync.Mutex
	refs int
}

// opAllServers is the key for panel-wide data work (leftover folders, Crafty
// import). Server ids only contain a-z, 0-9 and dashes, so "*" cannot clash.
const opAllServers = "*"

func (l *opLocks) ref(key string) *keyLock {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]*keyLock{}
	}
	k := l.m[key]
	if k == nil {
		k = &keyLock{}
		l.m[key] = k
	}
	k.refs++
	return k
}

func (l *opLocks) unref(key string, k *keyLock) {
	l.mu.Lock()
	defer l.mu.Unlock()
	k.refs--
	if k.refs == 0 {
		delete(l.m, key)
	}
}

// Lock waits for the current holder of key to finish and returns the unlock
// function. Callers must call it once, for example with defer.
func (l *opLocks) Lock(key string) func() {
	k := l.ref(key)
	k.mu.Lock()
	return func() {
		k.mu.Unlock()
		l.unref(key, k)
	}
}

// TryLock takes key only when it is free. It returns nil if another operation
// already holds key, so the caller must leave the request alone.
func (l *opLocks) TryLock(key string) func() {
	k := l.ref(key)
	if !k.mu.TryLock() {
		l.unref(key, k)
		return nil
	}
	return func() {
		k.mu.Unlock()
		l.unref(key, k)
	}
}

// errServerBusy is the reason shown when a server is already in use.
var errServerBusy = errors.New("another operation on this server is running (for example a backup); try again when it has finished")

// serverFileLock takes the lock that other mcpanel processes also follow, such
// as "mcpanel backup". The system drops it if a process dies. Starting the
// service outside the panel (systemctl, boot, crash restart) is not covered.
func (s *Server) serverFileLock(id string, wait bool) (func(), error) {
	if s.Cfg.DataDir == "" {
		return func() {}, nil // no data folder, so no other process to share with
	}
	f, err := os.OpenFile(filepath.Join(s.Cfg.DataDir, "server-"+id+".lock"), os.O_RDONLY|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	for {
		err = syscall.Flock(int(f.Fd()), how)
		if err == nil {
			return func() { f.Close() }, nil
		}
		if !errors.Is(err, syscall.EINTR) {
			f.Close()
			if errors.Is(err, syscall.EWOULDBLOCK) {
				return nil, errServerBusy
			}
			return nil, err
		}
	}
}

// lockServer waits for other operations on this server to finish, here and in
// other mcpanel processes. On an error nothing is locked and the caller must stop.
func (s *Server) lockServer(id string) (func(), error) {
	unlock := s.opMu.Lock(id)
	release, err := s.serverFileLock(id, true)
	if err != nil {
		unlock()
		log.Printf("lock server %s: %v", id, err)
		return nil, err
	}
	return func() { release(); unlock() }, nil
}

// tryLockServer is lockServer without waiting.
func (s *Server) tryLockServer(id string) (func(), error) {
	unlock := s.opMu.TryLock(id)
	if unlock == nil {
		return nil, errServerBusy
	}
	release, err := s.serverFileLock(id, false)
	if err != nil {
		unlock()
		return nil, err
	}
	return func() { release(); unlock() }, nil
}

// busy tries to claim the server for one operation. When it cannot, it writes
// the reason and returns nil, so callers only need to return. Otherwise the
// returned function releases the server and must be called.
func (s *Server) busy(w http.ResponseWriter, id string) func() {
	unlock, err := s.tryLockServer(id)
	switch {
	case errors.Is(err, errServerBusy):
		writeErr(w, 409, errServerBusy.Error())
	case err != nil:
		log.Printf("lock server %s: %v", id, err)
		writeErr(w, 500, "could not lock this server; check that the panel can write to its data folder")
	}
	return unlock
}

// busyData does the same for panel-wide data work that belongs to no one server.
func (s *Server) busyData(w http.ResponseWriter) func() {
	unlock := s.opMu.TryLock(opAllServers)
	if unlock == nil {
		writeErr(w, 409, "another data operation is running; try again shortly")
	}
	return unlock
}
