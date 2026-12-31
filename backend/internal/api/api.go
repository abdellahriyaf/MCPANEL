// Package api implements the HTTP API. Every rule is enforced here, never only in the UI.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mcpanel/internal/audit"
	"mcpanel/internal/auth"
	"mcpanel/internal/bridge"
	"mcpanel/internal/config"
	"mcpanel/internal/curseforge"
	"mcpanel/internal/mc"
	"mcpanel/internal/mcversion"
	"mcpanel/internal/modrinth"
	"mcpanel/internal/profiles"
	"mcpanel/internal/store"
	"mcpanel/internal/svc"
)

type Server struct {
	detected   sync.Map           // recent server detections, so screen refreshes do not rescan every time
	CurseForge *curseforge.Client // nil uses the real service
	Cfg        *config.Config
	Store      *store.Store
	Audit      *audit.Logger
	Ctl        svc.Controller
	Modr       *modrinth.Client
	Sess       *auth.Manager
	Lim        *auth.Limiter
	Web        http.Handler
	// Ping reads the live player list; nil uses the real Server List Ping.
	Ping func(ctx context.Context, host string, port int) (*mc.Ping, error)

	// Send delivers one allow-listed command line to a server; nil uses its stdin FIFO.
	Send func(i config.Instance, line string) error

	imu           sync.RWMutex
	managed       []config.Instance // servers created in the panel (persisted in SQLite)
	opMu          opLocks           // per-server operation locks; see oplocks.go
	cloudJobs     sync.WaitGroup    // running cloud uploads and restores, awaited on shutdown
	shuttingDown  bool              // guarded by cloudMu, like cloudState
	shutdownOnce  sync.Once         // creates shutdownCh
	shutdownClose sync.Once         // closes shutdownCh in BeginShutdown
	shutdownCh    chan struct{}     // closed by BeginShutdown to end open event streams
	qMu           sync.Mutex
	queue         map[string][]dueJob // scheduled jobs waiting, per server; a key means a worker runs
	mapFailed     sync.Map            // map tile path -> region file time that could not be drawn
	streams       atomic.Int32
	bridgeMu      sync.RWMutex
	bridgeData    map[string]bridge.Heartbeat
}

const cookieName = "mcp_session"

var perms = map[string]map[string]bool{
	"owner":  {"read": true, "operate": true, "config": true, "audit": true},
	"staff":  {"read": true, "operate": true},
	"viewer": {"read": true},
}

// Risk classification of operations. "high" requires explicit confirmation.
var risk = map[string]string{"start": "low", "stop": "high", "restart": "high", "kill": "high", "world.switch": "high", "properties.write": "medium", "mods.install": "high", "mods.remove": "high", "backup.create": "low", "backup.restore": "high", "backup.delete": "high", "console.kick": "high", "console.high_risk": "high", "instance.delete": "high", "instance.create": "medium", "trash.restore": "medium", "trash.delete": "high"}

type ctx struct {
	User string
	Role string
}

// BridgeHandler is served only by the dedicated loopback listener configured
// by bridgeListen. It is intentionally absent from the public application mux.
func (s *Server) BridgeHandler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /internal/bridge/v1/heartbeat", s.bridgeHeartbeat)
	m.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeErr(w, 404, "not found") }))
	return secure(m)
}

func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("POST /api/login", s.login)
	m.HandleFunc("POST /api/logout", s.guard("read", s.logout))
	m.HandleFunc("GET /api/me", s.guard("read", s.me))
	m.HandleFunc("GET /api/features", s.guard("read", s.features))
	m.HandleFunc("GET /api/instances", s.guard("read", s.list))
	m.HandleFunc("GET /api/events", s.guard("read", s.events))
	m.HandleFunc("POST /api/instances/{id}/power", s.guard("operate", s.power))
	m.HandleFunc("GET /api/instances/{id}/logs", s.guard("operate", s.logs))
	m.HandleFunc("GET /api/instances/{id}/files", s.guard("read", s.files))
	m.HandleFunc("GET /api/instances/{id}/logfile", s.guard("operate", s.logFile))
	m.HandleFunc("GET /api/instances/{id}/download", s.guard("config", s.download))
	m.HandleFunc("POST /api/instances/{id}/upload", s.guard("config", s.upload))
	m.HandleFunc("GET /api/instances/{id}/schedule", s.guard("read", s.schedule))
	m.HandleFunc("PUT /api/instances/{id}/schedule", s.guard("config", s.schedule))
	m.HandleFunc("POST /api/instances/{id}/perf", s.guard("operate", s.perf))
	m.HandleFunc("PUT /api/instances/{id}/files", s.guard("config", s.files))
	m.HandleFunc("DELETE /api/instances/{id}/files", s.guard("config", s.deleteFiles))
	m.HandleFunc("GET /api/instances/{id}/properties", s.guard("read", s.getProps))
	m.HandleFunc("PUT /api/instances/{id}/properties", s.guard("config", s.putProps))
	m.HandleFunc("GET /api/instances/{id}/worlds", s.guard("read", s.worlds))
	m.HandleFunc("POST /api/instances/{id}/worlds/switch", s.guard("config", s.switchWorld))
	m.HandleFunc("GET /api/account", s.guard("read", s.accountGet))
	m.HandleFunc("POST /api/account", s.guard("read", s.accountSave))
	m.HandleFunc("POST /api/instances/{id}/modpacks", s.guard("config", s.modpackInstall))
	m.HandleFunc("GET /api/progress", s.guard("read", s.progressGet))
	m.HandleFunc("GET /api/cloud", s.guard("config", s.cloudGet))
	m.HandleFunc("POST /api/cloud", s.guard("config", s.cloudSave))
	m.HandleFunc("POST /api/cloud/enabled", s.guard("config", s.cloudSwitch))
	m.HandleFunc("POST /api/cloud/upload", s.guard("config", s.cloudStart))
	m.HandleFunc("POST /api/cloud/oauth", s.guard("config", s.oauthStart))
	m.HandleFunc("GET /oauth/cloud", s.oauthBack)
	m.HandleFunc("GET /api/users", s.guard("config", s.userList))
	m.HandleFunc("POST /api/users", s.guard("config", s.userSave))
	m.HandleFunc("DELETE /api/users/{name}", s.guard("config", s.userDelete))
	m.HandleFunc("GET /api/curseforge", s.guard("config", s.cfStatus))
	m.HandleFunc("PUT /api/curseforge", s.guard("config", s.cfSetKey))
	m.HandleFunc("GET /api/instances/{id}/curseforge/search", s.guard("config", s.cfSearch))
	m.HandleFunc("GET /api/curseforge/categories", s.guard("config", s.cfCategories))
	m.HandleFunc("GET /api/instances/{id}/curseforge/{mod}/files", s.guard("config", s.cfFiles))
	m.HandleFunc("POST /api/instances/{id}/curseforge/install", s.guard("config", s.cfInstall))
	m.HandleFunc("GET /api/mods/search", s.guard("read", s.modSearch))
	m.HandleFunc("GET /api/mods/project/{pid}", s.guard("read", s.modProject))
	m.HandleFunc("GET /api/instances/{id}/live", s.guard("read", s.live))
	m.HandleFunc("GET /api/instances/{id}/live/history", s.guard("read", s.liveHistory))
	m.HandleFunc("GET /api/instances/{id}/crash", s.guard("read", s.crash))
	m.HandleFunc("GET /api/instances/{id}/catalog", s.guard("read", s.catalogSearch))
	m.HandleFunc("GET /api/instances/{id}/catalog/{pid}/versions", s.guard("read", s.catalogVersions))
	m.HandleFunc("GET /api/instances/{id}/datapacks", s.guard("read", s.datapacksInstalled))
	m.HandleFunc("DELETE /api/instances/{id}/datapacks", s.guard("config", s.datapackRemove))
	m.HandleFunc("GET /api/instances/{id}/mods/updates", s.guard("read", s.modUpdates))
	m.HandleFunc("GET /api/instances/{id}/mods", s.guard("read", s.modsInstalled))
	m.HandleFunc("POST /api/instances/{id}/mods", s.guard("config", s.modInstall))
	m.HandleFunc("POST /api/instances/{id}/mods/toggle", s.guard("config", s.modToggle))
	m.HandleFunc("DELETE /api/instances/{id}/mods", s.guard("config", s.modRemove))
	m.HandleFunc("GET /api/instances/{id}/backups", s.guard("read", s.backupList))
	m.HandleFunc("POST /api/instances/{id}/backups", s.guard("operate", s.backupCreate))
	m.HandleFunc("POST /api/instances/{id}/backups/restore", s.guard("config", s.backupRestore))
	m.HandleFunc("POST /api/instances/{id}/backups/from-cloud", s.guard("config", s.cloudRestore))
	m.HandleFunc("DELETE /api/instances/{id}/backups", s.guard("config", s.backupDelete))
	m.HandleFunc("PUT /api/instances/{id}/backups/keep", s.guard("config", s.backupKeep))
	m.HandleFunc("GET /api/instances/{id}/backups/{name}/download", s.guard("config", s.backupDownload))
	m.HandleFunc("GET /api/instances/{id}/map", s.guard("read", s.worldMap))
	m.HandleFunc("GET /api/instances/{id}/marks", s.guard("read", s.marks))
	m.HandleFunc("POST /api/instances/{id}/marks", s.guard("config", s.marks))
	m.HandleFunc("GET /api/instances/{id}/map/tile", s.guard("read", s.mapTile))
	m.HandleFunc("POST /api/instances/{id}/map/export", s.guard("config", s.mapExport))
	m.HandleFunc("GET /api/instances/{id}/players", s.guard("read", s.players))
	m.HandleFunc("POST /api/instances/{id}/players/{uuid}/inventory", s.guard("config", s.setSlot))
	m.HandleFunc("POST /api/instances/{id}/players/{uuid}/magic", s.guard("config", s.playerMagic))
	m.HandleFunc("GET /api/instances/{id}/registry", s.guard("read", s.registryGet))
	m.HandleFunc("POST /api/instances/{id}/registry/export", s.guard("config", s.registryUpload))
	m.HandleFunc("DELETE /api/instances/{id}/registry/export", s.guard("config", s.registryDelete))
	m.HandleFunc("GET /api/instances/{id}/registry/icon/{key}", s.guard("read", s.registryIcon))
	m.HandleFunc("GET /api/instances/{id}/players/{uuid}/effect-queue", s.guard("read", s.effectQueueList))
	m.HandleFunc("POST /api/instances/{id}/players/{uuid}/effect-queue", s.guard("config", s.effectQueueAdd))
	m.HandleFunc("DELETE /api/instances/{id}/players/{uuid}/effect-queue/{eid}", s.guard("config", s.effectQueueDelete))
	m.HandleFunc("GET /api/armor-rule", s.guard("read", s.armorRule))
	m.HandleFunc("PUT /api/armor-rule", s.guard("config", s.armorRule))
	m.HandleFunc("GET /api/instances/{id}/itemsearch", s.guard("operate", s.itemSearch))
	m.HandleFunc("GET /api/instances/{id}/players/{uuid}/inventory", s.guard("operate", s.inventory))
	m.HandleFunc("POST /api/instances/{id}/console", s.guard("operate", s.console))
	m.HandleFunc("GET /api/instances/{id}/logs/stream", s.guard("operate", s.logStream))
	m.HandleFunc("GET /api/health", s.guard("read", s.health))
	m.HandleFunc("GET /api/alerts", s.guard("config", s.alerts))
	m.HandleFunc("POST /api/alerts", s.guard("config", s.alerts))
	m.HandleFunc("GET /api/history", s.guard("read", s.history))
	m.HandleFunc("POST /api/instances", s.guard("config", s.instCreate))
	m.HandleFunc("GET /api/versions", s.guard("config", s.versions))
	m.HandleFunc("GET /api/instances/{id}/players/{uuid}/head", s.guard("read", s.head))
	m.HandleFunc("GET /api/trash", s.guard("config", s.trashList))
	m.HandleFunc("POST /api/trash/{id}/restore", s.guard("config", s.trashRestore))
	m.HandleFunc("DELETE /api/trash/{id}", s.guard("config", s.trashDelete))
	m.HandleFunc("GET /api/leftovers", s.guard("config", s.leftovers))
	m.HandleFunc("POST /api/leftovers/delete", s.guard("config", s.deleteLeftover))
	m.HandleFunc("POST /api/instances/{id}/rebuild", s.guard("config", s.rebuild))
	m.HandleFunc("POST /api/instances/{id}/worlds/delete", s.guard("config", s.deleteWorld))
	m.HandleFunc("PATCH /api/instances/{id}", s.guard("config", s.instUpdate))
	m.HandleFunc("DELETE /api/instances/{id}", s.guard("config", s.instDelete))
	m.HandleFunc("GET /api/item-assets", s.guard("read", s.itemAssets))
	m.HandleFunc("GET /api/item-assets/{name}", s.guard("read", s.itemAsset))
	m.HandleFunc("GET /api/audit", s.guard("audit", s.auditTail))
	m.HandleFunc("GET /api/proposals", s.guard("config", s.proposalList))
	m.HandleFunc("GET /api/migration/crafty/dry-run", s.guard("config", s.craftyDryRun))
	m.HandleFunc("POST /api/migration/crafty/import", s.guard("config", s.craftyImport))
	m.HandleFunc("POST /api/proposals/{id}/approve", s.guard("config", s.proposalApprove))
	m.HandleFunc("POST /api/proposals/{id}/reject", s.guard("config", s.proposalReject))
	m.Handle("/internal/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeErr(w, 404, "not found") }))
	m.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeErr(w, 404, "not found") }))
	m.Handle("/", s.Web)
	return secure(m)
}

func secure(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https://cdn.modrinth.com data:; style-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("Referrer-Policy", "no-referrer")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			hd.Set("Cache-Control", "no-store")
		}
		h.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		writeErr(w, 415, "JSON required")
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		writeErr(w, 400, "invalid request body")
		return false
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		writeErr(w, 400, "request body must contain exactly one JSON value")
		return false
	}
	return true
}

func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	return o == "http://"+r.Host || o == "https://"+r.Host
}

func (s *Server) guard(perm string, h func(http.ResponseWriter, *http.Request, ctx)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil {
			writeErr(w, 401, "login required")
			return
		}
		sess, ok := s.Sess.Get(c.Value)
		if !ok {
			writeErr(w, 401, "session expired")
			return
		}
		current, exists := s.Store.Get(sess.User)
		if !exists || current.Role != sess.Role {
			s.Sess.Delete(c.Value)
			writeErr(w, 401, "account changed; sign in again")
			return
		}
		if s.needsMFA(current) {
			s.Sess.Delete(c.Value)
			writeErr(w, 401, "this owner account needs an authenticator code; see set-owner")
			return
		}
		if !perms[current.Role][perm] {
			writeErr(w, 403, "you do not have permission for this")
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			if !sameOrigin(r) || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(sess.CSRF)) != 1 {
				writeErr(w, 403, "request rejected (CSRF check)")
				return
			}
		}
		h(w, r, ctx{sess.User, current.Role})
	}
}

// stillAllowed repeats the sign-in and permission checks for an open stream.
func (s *Server) stillAllowed(r *http.Request, perm string) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	sess, ok := s.Sess.Peek(c.Value)
	if !ok {
		return false
	}
	u, exists := s.Store.Get(sess.User)
	return exists && u.Role == sess.Role && !s.needsMFA(u) && perms[u.Role][perm]
}

// needsMFA reports an owner account that may not be used yet. Owners must have an
// authenticator, including accounts imported from users.json. Only -dev is exempt.
func (s *Server) needsMFA(u store.User) bool {
	return !s.Cfg.Dev && u.Role == "owner" && (!u.TOTPEnabled || u.TOTPSecret == "")
}

func remoteIP(r *http.Request) (net.IP, error) {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return nil, fmt.Errorf("invalid remote address")
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return nil, fmt.Errorf("invalid remote address")
	}
	return ip, nil
}

// clientIP trusts forwarding metadata only when the immediate peer is explicitly
// configured as a trusted proxy. X-Forwarded-For is parsed from right to left;
// trusted hops are skipped and the first untrusted address is the client.
func (s *Server) clientIP(r *http.Request) (string, error) {
	peer, err := remoteIP(r)
	if err != nil {
		return "", err
	}
	trusted := make([]*net.IPNet, 0, len(s.Cfg.TrustedProxies))
	for _, raw := range s.Cfg.TrustedProxies {
		_, network, parseErr := net.ParseCIDR(raw)
		if parseErr != nil {
			return "", fmt.Errorf("invalid trusted proxy configuration")
		}
		trusted = append(trusted, network)
	}
	isTrusted := func(ip net.IP) bool {
		for _, network := range trusted {
			if network.Contains(ip) {
				return true
			}
		}
		return false
	}
	if !isTrusted(peer) {
		return peer.String(), nil // ignore forwarding headers from untrusted peers
	}
	xff := r.Header.Get("X-Forwarded-For")
	if strings.TrimSpace(xff) == "" {
		return "", fmt.Errorf("trusted proxy request is missing X-Forwarded-For")
	}
	parts := strings.Split(xff, ",")
	ips := make([]net.IP, len(parts))
	for i, part := range parts {
		part = strings.TrimSpace(part)
		ip := net.ParseIP(part)
		if ip == nil || strings.ContainsAny(part, " %\t\r\n") {
			return "", fmt.Errorf("malformed X-Forwarded-For")
		}
		ips[i] = ip
	}
	for i := len(ips) - 1; i >= 0; i-- {
		if !isTrusted(ips[i]) {
			return ips[i].String(), nil
		}
	}
	return "", fmt.Errorf("X-Forwarded-For contains no untrusted client address")
}

// limitAddr is the address used for login limits. One IPv6 user normally holds a
// whole /64, so it counts as one address.
func limitAddr(ip string) string {
	p := net.ParseIP(ip)
	if p == nil || p.To4() != nil {
		return ip
	}
	return p.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct{ Username, Password, Code string }
	if !sameOrigin(r) || !decode(w, r, &req) {
		if sameOrigin(r) == false {
			writeErr(w, 403, "request rejected")
		}
		return
	}
	username := req.Username
	if len(username) > 64 {
		username = "invalid"
	}
	ip, ipErr := s.clientIP(r)
	if ipErr != nil {
		writeErr(w, 400, "invalid client address")
		return
	}
	// The short lock is per account and address, so a stranger cannot lock the owner out.
	addr := limitAddr(ip)
	ku, ki := "u:"+strings.ToLower(username)+"|"+addr, "i:"+addr
	// Wrong codes are also counted across addresses. Only someone who already knows the
	// password can add to this, so it too cannot be used to lock out the owner.
	kc := "c:" + strings.ToLower(username)
	// Each attempt is counted before anything is checked: five per account and address,
	// with a much looser per-address ceiling.
	const perUser, perAddr = 5, 40
	tooMany := func() {
		writeErr(w, 429, "too many failed attempts; try again in a few minutes")
	}
	if !s.Lim.Take(ku, perUser, 5*time.Minute) {
		tooMany()
		return
	}
	if !s.Lim.Take(ki, perAddr, 5*time.Minute) {
		s.Lim.Refund(ku, perUser)
		tooMany()
		return
	}
	fail := func(why string) {
		s.Audit.Log(username, "login", "", "denied", why+" (client IP "+ip+")")
		writeErr(w, 401, "incorrect username, password or code")
	}
	if len(req.Username) == 0 || len(req.Username) > 64 || len(req.Password) == 0 || len(req.Password) > 1024 || (len(req.Code) != 0 && len(req.Code) != 6) {
		if len(req.Password) > 1024 {
			auth.DummyVerify(req.Password[:1024])
		} else {
			auth.DummyVerify(req.Password)
		}
		fail("invalid credential format")
		return
	}
	u, ok := s.Store.Get(req.Username)
	if !ok {
		auth.DummyVerify(req.Password)
		fail("unknown user")
		return
	}
	if !auth.VerifyPassword(req.Password, u.PassHash) {
		fail("bad password")
		return
	}
	if s.needsMFA(u) {
		// The password was right, so it is safe to say what is missing.
		s.Lim.Refund(ku, perUser)
		s.Lim.Refund(ki, perAddr)
		s.Audit.Log(u.Name, "login", "", "denied", "owner account without authenticator (client IP "+ip+")")
		writeErr(w, 403, "this owner account has no authenticator code yet. On the server, run mcpanel set-owner for this user, then sign in again.")
		return
	}
	if u.TOTPEnabled {
		if u.TOTPSecret == "" {
			fail("authenticator enabled without a secret")
			return
		}
		if !s.Lim.Take(kc, 20, 15*time.Minute) {
			writeErr(w, 429, "too many wrong codes; try again in a few minutes")
			return
		}
		step, valid := auth.MatchTOTPStep(u.TOTPSecret, req.Code, time.Now())
		if !valid {
			fail("bad code")
			return
		}
		consumed, consumeErr := s.Store.ConsumeTOTPStep(u.Name, step)
		if consumeErr != nil {
			writeErr(w, 500, "could not verify one-time code")
			return
		}
		if !consumed {
			fail("replayed code")
			return
		}
	}
	s.Lim.Reset(ku)
	s.Lim.Reset(kc)
	s.Lim.Refund(ki, perAddr)
	tok, sess, err := s.Sess.Create(u.Name, u.Role)
	if err != nil {
		writeErr(w, 500, "could not create login session")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", HttpOnly: true, Secure: s.Cfg.SecureCookies, SameSite: http.SameSiteStrictMode, MaxAge: 12 * 3600})
	s.Audit.Log(u.Name, "login", "", "ok", "")
	writeJSON(w, 200, map[string]any{"user": u.Name, "role": u.Role, "csrf": sess.CSRF, "dev": s.Cfg.Dev})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, c ctx) {
	if ck, err := r.Cookie(cookieName); err == nil {
		s.Sess.Delete(ck.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.Cfg.SecureCookies, SameSite: http.SameSiteStrictMode})
	s.Audit.Log(c.User, "logout", "", "ok", "")
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, c ctx) {
	ck, _ := r.Cookie(cookieName)
	sess, _ := s.Sess.Get(ck.Value)
	writeJSON(w, 200, map[string]any{"user": c.User, "role": c.Role, "csrf": sess.CSRF, "dev": s.Cfg.Dev})
}

func (s *Server) features(w http.ResponseWriter, _ *http.Request, _ ctx) {
	f := func(k, n, st string, ok bool, note string) map[string]any {
		return map[string]any{"key": k, "name": n, "stage": st, "implemented": ok, "note": note}
	}
	writeJSON(w, 200, []any{
		f("overview", "Server overview & power", "M1/M2", true, ""),
		f("logs", "Logs", "M1", true, ""),
		f("config", "Server settings", "M2", true, "A limited, safe set of settings."),
		f("worlds", "World switching", "M2", true, "Only while the server is stopped."),
		f("mods", "Mods (Modrinth)", "M2", true, "Search, install (hash-verified) and remove. Restart the server to apply."),
		f("backups", "Backups", "M2", true, "Encrypted Restic snapshots; server must be stopped for a consistent backup and restore."),
		f("players", "Players", "M3", true, "Online-player status, positions, health and inventory are read over local RCON (and via the optional Fabric bridge); old versions fall back to the last saved player file."),
		f("console", "Console", "M4", true, "Live log plus allow-listed commands (list, say, save-all, whitelist, kick, time, weather, difficulty). The owner may also run other Minecraft commands after confirming. RCON connects only to 127.0.0.1; no shell."),
		func() map[string]any {
			m := f("servers", "Servers", "M2", true, "Create, configure and remove servers.")
			m["createEnabled"] = s.Cfg.InstancesRoot != ""
			m["installEnabled"] = s.Cfg.InstancesRoot != "" && installReady()
			return m
		}(),
		f("mcp", "Claude (MCP) access", "M5", true, "Private SSH stdio tools; server power actions require owner approval."),
		f("migration", "Crafty migration", "M5", true, "Read-only dry run and non-destructive staged copy from a configured Crafty staging directory."),
	})
}

func (s *Server) inst(w http.ResponseWriter, r *http.Request) *config.Instance {
	id := r.PathValue("id")
	for _, i := range s.instances() {
		if i.ID == id {
			return &i
		}
	}
	writeErr(w, 404, "unknown server instance")
	return nil
}

type statusOut struct {
	VersionKnown bool   `json:"versionKnown"`
	VersionGroup string `json:"versionGroup"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	MCVersion    string `json:"mcVersion"`
	Loader       string `json:"loader"`
	ProfileID    string `json:"profileId"`
	Support      string `json:"supportLabel"`
	Tier         string `json:"tier"`
	Confidence   string `json:"detectionConfidence"`
	JavaVersion  string `json:"javaVersion"`
	JavaRange    string `json:"expectedJavaRange"`
	Managed      bool   `json:"managed"`
	LogFile      string `json:"logFile,omitempty"`
	CommandFifo  string `json:"commandFifo,omitempty"`
	BackupKeep   int    `json:"backupKeep,omitempty"`
	svc.Status
	Error string `json:"error,omitempty"`
}

func (s *Server) statusOf(r *http.Request, i config.Instance) statusOut {
	return s.statusCtx(r.Context(), i)
}

const detectionTTL = 10 * time.Second

type cachedDetection struct {
	d  profiles.Detection
	at time.Time
}

func (s *Server) detection(i config.Instance) (profiles.Detection, error) {
	// The key holds the owner's choices, so "Set version" applies at once.
	cacheKey := i.Dir + "\x00" + i.Loader + "\x00" + i.MCVersion
	if v, ok := s.detected.Load(cacheKey); ok {
		if c := v.(cachedDetection); time.Since(c.at) < detectionTTL {
			return c.d, nil
		}
	}
	d, err := profiles.Detect(i.Dir, i.Loader, i.MCVersion)
	if err != nil {
		core, _ := profiles.Find("unknown", "")
		return profiles.Detection{Profile: core, Loader: "unknown", Tier: "core", Confidence: "Profile detection failed; safe Core-only fallback."}, err
	}
	// An unknown version is looked up again next time.
	if mcversion.Parse(d.MinecraftVersion).Known {
		s.detected.Store(cacheKey, cachedDetection{d, time.Now()})
	}
	return d, nil
}

func (s *Server) statusCtx(c context.Context, i config.Instance) statusOut {
	st, err := s.Ctl.Status(c, i.Unit)
	d, detectErr := s.detection(i)
	if d.JavaVersion == "" {
		d.JavaVersion = profiles.DetectJavaFromPID(st.PID)
	}
	javaRange := javaForVersion(d.MinecraftVersion, d.Profile.JavaVersionRange)
	version := mcversion.Parse(d.MinecraftVersion)
	o := statusOut{VersionKnown: version.Known, VersionGroup: version.Group(), ID: i.ID, Name: i.Name, MCVersion: d.MinecraftVersion, Loader: d.Loader, ProfileID: d.Profile.ID, Support: d.Profile.SupportLabel, Tier: d.Tier, Confidence: d.Confidence, JavaVersion: d.JavaVersion, JavaRange: javaRange, Managed: i.Managed, LogFile: i.LogFile, CommandFifo: i.CommandFifo, BackupKeep: i.BackupKeep, Status: st}
	if detectErr != nil {
		o.Confidence = d.Confidence
		o.Tier = "core"
		o.ProfileID = "core"
		o.Support = "unsupported"
		o.JavaRange = d.Profile.JavaVersionRange
	}
	if err != nil {
		o.Error = "could not read service status"
		o.State = "unknown"
	}
	return o
}

func (s *Server) list(w http.ResponseWriter, r *http.Request, _ ctx) {
	out := []statusOut{}
	for _, i := range s.instances() {
		out = append(out, s.statusOf(r, i))
	}
	writeJSON(w, 200, out)
}

var streamCheck = 5 * time.Second

// events pushes only changed statuses; work happens only while a browser is connected.
func (s *Server) events(w http.ResponseWriter, r *http.Request, _ ctx) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	last := map[string]string{}
	push := func() {
		var changed []statusOut
		for _, i := range s.instances() {
			o := s.statusOf(r, i)
			b, _ := json.Marshal(o)
			if last[i.ID] != string(b) {
				last[i.ID] = string(b)
				changed = append(changed, o)
			}
		}
		if len(changed) > 0 {
			b, _ := json.Marshal(changed)
			fmt.Fprintf(w, "event: status\ndata: %s\n\n", b)
			fl.Flush()
		}
	}
	push()
	t := time.NewTicker(streamCheck)
	defer t.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.shutdownChan():
			return
		case <-t.C:
			if !s.stillAllowed(r, "read") {
				return
			}
			push()
		}
	}
}

func (s *Server) power(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req struct {
		Action  string `json:"action"`
		Confirm bool   `json:"confirm"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Action == "kill" && c.Role != "owner" {
		writeErr(w, 403, "only the owner can use Kill")
		return
	}
	rk, ok := risk[req.Action]
	if !ok || (req.Action != "start" && req.Action != "stop" && req.Action != "restart" && req.Action != "kill") {
		writeErr(w, 400, "unknown action")
		return
	}
	if rk == "high" && !req.Confirm {
		writeJSON(w, 409, map[string]string{"error": "confirmation required", "code": "confirmation_required", "risk": rk})
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	st := s.statusOf(r, *i)
	switch {
	case req.Action == "start" && st.State == "active":
		writeErr(w, 409, "the server is already running")
		return
	case req.Action == "stop" && st.State != "active":
		writeErr(w, 409, "the server is not running")
		return
	case req.Action == "kill" && st.State != "active":
		writeErr(w, 409, "the server is not running")
		return
	}
	// Servers made before Update 51 have no RCON; turn it on before they start.
	if i.Managed && strings.HasPrefix(i.Unit, "mcserver@") && (req.Action == "start" || req.Action == "restart") {
		if err := s.ensureRCON(i.Dir, s.instances()); err != nil {
			s.Audit.Log(c.User, "rcon.setup", i.ID, "error", err.Error())
		}
	}
	if err := s.Ctl.Do(r.Context(), i.Unit, req.Action); err != nil {
		s.Audit.Log(c.User, "power."+req.Action, i.ID, "failed", err.Error())
		msg := "the service manager refused the operation"
		if i.Managed && !strings.HasPrefix(i.Unit, "mcserver@") {
			msg = "this server is only an empty folder with no service. Remove it and add it again with \"Install a server\"."
		}
		writeErr(w, 502, msg)
		return
	}
	s.Audit.Log(c.User, "power."+req.Action, i.ID, "ok", "risk="+rk)
	writeJSON(w, 202, s.statusOf(r, *i))
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	if n < 1 || n > 1000 {
		n = 200
	}
	lines, err := mc.TailLog(i.Dir, i.LogFile, n)
	if err != nil {
		writeErr(w, 404, "log file not available")
		return
	}
	d, detectErr := s.detection(*i)
	events := []profiles.LogEvent{}
	if detectErr == nil {
		for _, line := range lines {
			if event, ok := profiles.ParseLogLine(d.Profile, line); ok {
				events = append(events, event)
			}
		}
	}
	writeJSON(w, 200, map[string]any{"lines": lines, "events": events, "profileId": d.Profile.ID, "tier": d.Tier, "simulated": s.Cfg.Dev})
}

func (s *Server) getProps(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	all, err := mc.ReadProperties(i.Dir)
	if err != nil {
		writeErr(w, 404, "server.properties not available")
		return
	}
	vals := map[string]string{}
	for k := range mc.Editable {
		// Only send keys the file has. Older versions have no simulation-distance,
		// and an empty string would fail validation when the form is saved.
		if v, ok := all[k]; ok {
			vals[k] = v
		}
	}
	writeJSON(w, 200, map[string]any{"values": vals, "levelName": all["level-name"], "simulated": s.Cfg.Dev})
}

func (s *Server) putProps(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req struct {
		Values map[string]string `json:"values"`
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.Values) == 0 || len(req.Values) > 20 {
		writeErr(w, 400, "no settings supplied")
		return
	}
	for k, v := range req.Values {
		if err := mc.ValidateProperty(k, v); err != nil {
			writeErr(w, 422, k+": "+err.Error())
			return
		}
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if st := s.statusOf(r, *i); !stopped(st.State) {
		writeErr(w, 409, "stop the server before changing server.properties")
		return
	}
	if err := mc.SetProperties(i.Dir, req.Values); err != nil {
		s.Audit.Log(c.User, "properties.write", i.ID, "failed", "")
		writeErr(w, 500, "could not save settings")
		return
	}
	keys := make([]string, 0, len(req.Values))
	for k := range req.Values {
		keys = append(keys, k)
	}
	s.Audit.Log(c.User, "properties.write", i.ID, "ok", strings.Join(keys, ","))
	writeJSON(w, 200, map[string]any{"ok": true, "restartNeeded": true})
}

func (s *Server) worlds(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	ws, err := mc.ListWorlds(i.Dir)
	if err != nil {
		writeErr(w, 404, "worlds not available")
		return
	}
	writeJSON(w, 200, map[string]any{"worlds": ws, "simulated": s.Cfg.Dev})
}

func (s *Server) switchWorld(w http.ResponseWriter, r *http.Request, c ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	var req struct {
		World   string `json:"world"`
		Confirm bool   `json:"confirm"`
		Create  bool   `json:"create"`
	}
	if !decode(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeJSON(w, 409, map[string]string{"error": "confirmation required", "code": "confirmation_required", "risk": risk["world.switch"]})
		return
	}
	unlock := s.busy(w, i.ID)
	if unlock == nil {
		return
	}
	defer unlock()
	if st := s.statusOf(r, *i); !stopped(st.State) {
		writeErr(w, 409, "stop the server before switching worlds")
		return
	}
	change := mc.SwitchWorld
	if req.Create {
		change = mc.NewWorld
	}
	if err := change(i.Dir, req.World); err != nil {
		s.Audit.Log(c.User, "world.switch", i.ID, "failed", err.Error())
		writeErr(w, 422, err.Error())
		return
	}
	s.Audit.Log(c.User, "world.switch", i.ID, "ok", req.World)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) modInstance(r *http.Request) (string, string) {
	for _, i := range s.instances() {
		if i.ID == r.URL.Query().Get("instance") {
			d, err := s.detection(i)
			if err != nil {
				return "", ""
			}
			return d.MinecraftVersion, d.Loader
		}
	}
	return "", ""
}

func (s *Server) modSearch(w http.ResponseWriter, r *http.Request, _ ctx) {
	q := r.URL.Query().Get("q")
	if len(q) > 100 {
		writeErr(w, 400, "search text too long")
		return
	}
	v, l := s.modInstance(r)
	if v == "" || l == "" || l == "unknown" {
		writeErr(w, 422, "server loader and Minecraft version are not detected; Modrinth filtering is unavailable")
		return
	}
	hits, err := s.Modr.Search(r.Context(), q, v, l, 20)
	if err != nil {
		writeErr(w, 502, "mod catalogue is not reachable right now")
		return
	}
	writeJSON(w, 200, map[string]any{"hits": hits, "filteredBy": map[string]string{"mcVersion": v, "loader": l}})
}

func (s *Server) modProject(w http.ResponseWriter, r *http.Request, _ ctx) {
	p, err := s.Modr.Project(r.Context(), r.PathValue("pid"))
	if err != nil {
		writeErr(w, 502, "mod information is not available")
		return
	}
	v, l := s.modInstance(r)
	comp := any(nil)
	if v != "" && l != "" && l != "unknown" {
		comp = modrinth.Contains(p.GameVersions, v) && modrinth.Contains(p.Loaders, l)
	}
	writeJSON(w, 200, map[string]any{"project": p, "compatible": comp})
}

func (s *Server) notImplemented(msg string) func(http.ResponseWriter, *http.Request, ctx) {
	return func(w http.ResponseWriter, _ *http.Request, _ ctx) { writeErr(w, 501, msg) }
}

func (s *Server) auditTail(w http.ResponseWriter, _ *http.Request, _ ctx) {
	ls, err := audit.Tail(s.Cfg.AuditLog, 100)
	if err != nil {
		writeErr(w, 500, "audit log unavailable")
		return
	}
	out := make([]json.RawMessage, 0, len(ls))
	for _, l := range ls {
		out = append(out, json.RawMessage(l))
	}
	writeJSON(w, 200, out)
}
