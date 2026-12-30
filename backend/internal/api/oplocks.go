package api

import (
	"net/http"
	"sync"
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

// lockServer waits for other operations on this server to finish.
func (s *Server) lockServer(id string) func() { return s.opMu.Lock(id) }

// busy tries to claim the server for one operation. When it is already busy it
// writes 409 and returns nil, so callers only need to return. Otherwise the
// returned function releases the server and must be called.
func (s *Server) busy(w http.ResponseWriter, id string) func() {
	unlock := s.opMu.TryLock(id)
	if unlock == nil {
		writeErr(w, 409, "another operation on this server is running; try again shortly")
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
