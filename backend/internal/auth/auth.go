// Package auth: password hashing (PBKDF2-HMAC-SHA256), TOTP (RFC 6238), sessions, lockout.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const pbkdfIters = 600000

// hashSlots bounds how many password hashes run at once, so a burst of logins
// cannot make every CPU core unusable for the panel and game servers.
var hashSlots = make(chan struct{}, 2)

func pbkdf2(pw, salt []byte, iter, keyLen int) []byte {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	prf := hmac.New(sha256.New, pw)
	hLen := prf.Size()
	n := (keyLen + hLen - 1) / hLen
	var dk []byte
	buf := make([]byte, 4)
	for b := 1; b <= n; b++ {
		prf.Reset()
		prf.Write(salt)
		binary.BigEndian.PutUint32(buf, uint32(b))
		prf.Write(buf)
		u := prf.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 2; i <= iter; i++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

func RandomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("cryptographic random source unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func HashPassword(pw string) (string, error) {
	if len(pw) < 12 {
		return "", errors.New("password must be at least 12 characters")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", errors.New("cryptographic random source unavailable")
	}
	h := pbkdf2([]byte(pw), salt, pbkdfIters, 32)
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", pbkdfIters, base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(h)), nil
}

var dummyHash, _ = HashPassword("dummy-password-for-timing")

// VerifyPassword is constant-time; pass dummyHash-equivalent via DummyVerify for unknown users.
func VerifyPassword(pw, enc string) bool {
	p := strings.Split(enc, "$")
	if len(p) != 4 || p[0] != "pbkdf2-sha256" {
		return false
	}
	it, err := strconv.Atoi(p[1])
	if err != nil || it < 100000 || it > 5000000 {
		return false
	}
	salt, e1 := base64.RawStdEncoding.DecodeString(p[2])
	want, e2 := base64.RawStdEncoding.DecodeString(p[3])
	if e1 != nil || e2 != nil || len(salt) != 16 || len(want) != 32 {
		return false
	}
	return subtle.ConstantTimeCompare(pbkdf2([]byte(pw), salt, it, 32), want) == 1
}

// DummyVerify burns equivalent time for unknown usernames.
func DummyVerify(pw string) { VerifyPassword(pw, dummyHash) }

func NewTOTPSecret() string {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		panic("cryptographic random source unavailable")
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
}

func TOTP(secret string, t time.Time) (string, error) {
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(secret))
	if err != nil {
		return "", err
	}
	m := hmac.New(sha1.New, key)
	var c [8]byte
	binary.BigEndian.PutUint64(c[:], uint64(t.Unix()/30))
	m.Write(c[:])
	s := m.Sum(nil)
	o := s[len(s)-1] & 0xf
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(s[o:o+4])&0x7fffffff)%1000000), nil
}

// MatchTOTPStep verifies a code in the standard +/- one-step drift window and
// returns the exact 30-second counter that matched. Callers must persist the
// returned counter atomically to prevent replay across processes/restarts.
func MatchTOTPStep(secret, code string, now time.Time) (int64, bool) {
	if len(code) != 6 {
		return 0, false
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	current := now.Unix() / 30
	matched := int64(-1)
	for _, step := range []int64{current - 1, current, current + 1} {
		if step < 0 {
			continue
		}
		c, err := TOTP(secret, time.Unix(step*30, 0))
		if err == nil && subtle.ConstantTimeCompare([]byte(c), []byte(code)) == 1 {
			matched = step
		}
	}
	return matched, matched >= 0
}

func VerifyTOTP(secret, code string, now time.Time) bool {
	_, ok := MatchTOTPStep(secret, code, now)
	return ok
}

type Session struct {
	User, Role, CSRF string
	created, last    time.Time
}

type SessionBackend interface {
	SaveSession(tokenHash, user, role, csrf string, created, lastSeen, expires time.Time) error
	ReadSession(tokenHash string) (user, role, csrf string, created, lastSeen, expires time.Time, found bool, err error)
	TouchSession(tokenHash string, lastSeen, expires time.Time) error
	DeleteSession(tokenHash string) error
	PurgeExpiredSessions(now time.Time) error
}

type Manager struct {
	mu      sync.Mutex
	m       map[string]*Session
	backend SessionBackend
}

const (
	idleTimeout = 30 * time.Minute
	absTimeout  = 12 * time.Hour
)

func NewManager(backends ...SessionBackend) *Manager {
	m := &Manager{m: map[string]*Session{}}
	if len(backends) > 0 {
		m.backend = backends[0]
	}
	return m
}

func key(tok string) string { h := sha256.Sum256([]byte(tok)); return hex.EncodeToString(h[:]) }

func sessionExpiry(created, last time.Time) time.Time {
	idle := last.Add(idleTimeout)
	absolute := created.Add(absTimeout)
	if idle.Before(absolute) {
		return idle
	}
	return absolute
}

func (m *Manager) Create(user, role string) (string, *Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	if m.backend != nil {
		if err := m.backend.PurgeExpiredSessions(now); err != nil {
			return "", nil, err
		}
	} else {
		for k, s := range m.m {
			if now.Sub(s.last) > idleTimeout || now.Sub(s.created) > absTimeout {
				delete(m.m, k)
			}
		}
	}
	tok := RandomToken(32)
	s := &Session{User: user, Role: role, CSRF: RandomToken(24), created: now, last: now}
	if m.backend != nil {
		if err := m.backend.SaveSession(key(tok), user, role, s.CSRF, now, now, sessionExpiry(now, now)); err != nil {
			return "", nil, err
		}
	} else {
		m.m[key(tok)] = s
	}
	return tok, s, nil
}

func (m *Manager) Get(tok string) (*Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := key(tok)
	now := time.Now().UTC()
	if m.backend != nil {
		user, role, csrf, created, lastSeen, expires, found, err := m.backend.ReadSession(h)
		if err != nil || !found {
			return nil, false
		}
		if now.After(expires) || now.Sub(lastSeen) > idleTimeout || now.Sub(created) > absTimeout {
			_ = m.backend.DeleteSession(h)
			return nil, false
		}
		// Persist activity at most once a minute: touching on every request would
		// rewrite the database for every poll and log stream tick.
		if now.Sub(lastSeen) >= time.Minute {
			_ = m.backend.TouchSession(h, now, sessionExpiry(created, now))
		}
		return &Session{User: user, Role: role, CSRF: csrf, created: created, last: now}, true
	}
	s, ok := m.m[h]
	if !ok {
		return nil, false
	}
	if now.Sub(s.last) > idleTimeout || now.Sub(s.created) > absTimeout {
		delete(m.m, h)
		return nil, false
	}
	s.last = now
	return s, true
}

// Peek reports a session without counting as activity, so that an open live
// stream cannot keep a sign-in alive for ever.
func (m *Manager) Peek(tok string) (*Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := key(tok)
	var s Session
	if m.backend != nil {
		user, role, csrf, created, lastSeen, expires, found, err := m.backend.ReadSession(h)
		if err != nil || !found || time.Now().After(expires) {
			return nil, false
		}
		s = Session{User: user, Role: role, CSRF: csrf, created: created, last: lastSeen}
	} else if p, ok := m.m[h]; ok {
		s = *p
	} else {
		return nil, false
	}
	now := time.Now().UTC()
	if now.Sub(s.last) > idleTimeout || now.Sub(s.created) > absTimeout {
		return nil, false
	}
	return &s, true
}

func (m *Manager) Delete(tok string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.backend != nil {
		_ = m.backend.DeleteSession(key(tok))
		return
	}
	delete(m.m, key(tok))
}

// Limiter locks a key after 5 consecutive failures for 5 minutes.
type Limiter struct {
	mu sync.Mutex
	m  map[string]*rec
}
type rec struct {
	n     int
	until time.Time
	last  time.Time
}

func NewLimiter() *Limiter { return &Limiter{m: map[string]*rec{}} }
func (l *Limiter) Blocked(k string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	r := l.m[k]
	if r == nil {
		return false
	}
	if now.Sub(r.last) > 15*time.Minute && !now.Before(r.until) {
		delete(l.m, k)
		return false
	}
	return now.Before(r.until)
}
func (l *Limiter) Fail(k string) { l.FailWith(k, 5, 5*time.Minute) }

// FailWith records a failure and locks this key after threshold failures.
func (l *Limiter) FailWith(k string, threshold int, duration time.Duration) {
	if threshold < 1 {
		threshold = 1
	}
	if duration <= 0 {
		duration = 5 * time.Minute
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.failLocked(k, threshold, duration)
}

func (l *Limiter) failLocked(k string, threshold int, duration time.Duration) {
	now := time.Now()
	for key, entry := range l.m {
		if now.Sub(entry.last) > 15*time.Minute && !now.Before(entry.until) {
			delete(l.m, key)
		}
	}
	r := l.m[k]
	if r == nil {
		if len(l.m) >= 4096 {
			var oldestKey string
			var oldest time.Time
			for key, entry := range l.m {
				if oldest.IsZero() || entry.last.Before(oldest) {
					oldestKey, oldest = key, entry.last
				}
			}
			delete(l.m, oldestKey)
		}
		r = &rec{}
		l.m[k] = r
	}
	r.last = now
	r.n++
	if r.n >= threshold {
		r.until = now.Add(duration)
		r.n = 0
	}
}

// Take counts an attempt before it is checked, so attempts sent at the same time
// cannot all get through. It reports false when the key is locked. The attempt that
// reaches the threshold is still allowed. Give it back with Refund if it was right.
func (l *Limiter) Take(k string, threshold int, duration time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if r := l.m[k]; r != nil && time.Now().Before(r.until) {
		return false
	}
	l.failLocked(k, threshold, duration)
	return true
}

// Refund removes one attempt counted by Take.
func (l *Limiter) Refund(k string, threshold int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r := l.m[k]
	switch {
	case r == nil:
	case r.n > 0:
		r.n--
	case time.Now().Before(r.until):
		r.n, r.until = threshold-1, time.Time{}
	}
}

func (l *Limiter) Reset(k string) { l.mu.Lock(); delete(l.m, k); l.mu.Unlock() }
