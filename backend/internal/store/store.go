// Package store provides transactional SQLite persistence for panel state.
// The legacy users.json file is imported once and retained as a recovery copy.
package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type User struct {
	Name         string `json:"name"`
	PassHash     string `json:"passHash"`
	TOTPSecret   string `json:"totpSecret"`
	TOTPEnabled  bool   `json:"totpEnabled"`
	Role         string `json:"role"`
	LastTOTPStep int64  `json:"-"`
}

type Proposal struct {
	ID         string          `json:"id"`
	Operation  string          `json:"operation"`
	Target     string          `json:"target"`
	Parameters json.RawMessage `json:"parameters"`
	Requester  string          `json:"requester"`
	Status     string          `json:"status"`
	CreatedAt  time.Time       `json:"createdAt"`
	ExpiresAt  time.Time       `json:"expiresAt"`
	DecidedBy  string          `json:"decidedBy,omitempty"`
	DecidedAt  *time.Time      `json:"decidedAt,omitempty"`
	Result     string          `json:"result,omitempty"`
}

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

var (
	ErrProposalLimit    = errors.New("pending proposal limit reached")
	ErrProposalCooldown = errors.New("proposal cooldown active")
)

const (
	maxPendingProposals = 10
	proposalCooldown    = 30 * time.Second
)

type Store struct {
	mu       sync.Mutex
	db       *sqliteDB
	dir      string
	totpAEAD cipher.AEAD
}

// Open initializes or upgrades the SQLite database at dataDir/panel.db.
// Existing users.json data is imported atomically once and never deleted.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dir, "panel.db")
	if st, err := os.Lstat(dbPath); err == nil {
		if !st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("panel.db must be a regular file, not a symlink or special file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	db, err := openSQLite(dbPath)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(dbPath, 0o600); err != nil {
		db.close()
		return nil, err
	}
	s := &Store{db: db, dir: dir}
	if err := s.migrate(); err != nil {
		db.close()
		return nil, err
	}
	if err := s.loadTOTPKey(); err != nil {
		db.close()
		return nil, err
	}
	if err := s.encryptExistingTOTPSecrets(); err != nil {
		db.close()
		return nil, err
	}
	if err := s.importLegacyUsers(); err != nil {
		db.close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { s.mu.Lock(); defer s.mu.Unlock(); return s.db.close() }

func (s *Store) migrate() error {
	if err := s.db.exec(`PRAGMA foreign_keys=ON; PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL; PRAGMA busy_timeout=5000; CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL); CREATE TABLE IF NOT EXISTS app_meta(key TEXT PRIMARY KEY, value TEXT NOT NULL);`); err != nil {
		return err
	}
	migrations := []string{
		`CREATE TABLE users(name TEXT PRIMARY KEY, pass_hash TEXT NOT NULL, totp_secret TEXT NOT NULL DEFAULT '', totp_enabled INTEGER NOT NULL DEFAULT 0 CHECK(totp_enabled IN (0,1)), role TEXT NOT NULL CHECK(role IN ('owner','viewer')), created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
         CREATE INDEX users_role_idx ON users(role);
         CREATE TABLE sessions(token_hash TEXT PRIMARY KEY, user_name TEXT NOT NULL REFERENCES users(name) ON DELETE CASCADE, role TEXT NOT NULL, csrf_token TEXT NOT NULL, created_at TEXT NOT NULL, last_seen_at TEXT NOT NULL, expires_at TEXT NOT NULL);
         CREATE INDEX sessions_user_idx ON sessions(user_name); CREATE INDEX sessions_expiry_idx ON sessions(expires_at);
         CREATE TABLE servers(id TEXT PRIMARY KEY, name TEXT NOT NULL, unit TEXT NOT NULL UNIQUE, directory TEXT NOT NULL UNIQUE, metadata_json TEXT NOT NULL, source TEXT NOT NULL CHECK(source IN ('config','managed','crafty')), created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
         CREATE TABLE settings(key TEXT PRIMARY KEY, value_json TEXT NOT NULL, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP);
         CREATE TABLE backups(id TEXT PRIMARY KEY, server_id TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE, backend TEXT NOT NULL, snapshot_id TEXT NOT NULL, metadata_json TEXT NOT NULL, created_at TEXT NOT NULL);
         CREATE INDEX backups_server_created_idx ON backups(server_id, created_at DESC);
         CREATE TABLE jobs(id TEXT PRIMARY KEY, kind TEXT NOT NULL, server_id TEXT REFERENCES servers(id) ON DELETE SET NULL, status TEXT NOT NULL, progress REAL NOT NULL DEFAULT 0, message TEXT NOT NULL DEFAULT '', metadata_json TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
         CREATE INDEX jobs_status_created_idx ON jobs(status, created_at DESC);
         CREATE TABLE audit_events(id INTEGER PRIMARY KEY AUTOINCREMENT, occurred_at TEXT NOT NULL, actor TEXT NOT NULL, action TEXT NOT NULL, target TEXT NOT NULL, outcome TEXT NOT NULL, detail TEXT NOT NULL);
         CREATE INDEX audit_events_time_idx ON audit_events(occurred_at DESC);
         CREATE TABLE mcp_proposals(id TEXT PRIMARY KEY, operation TEXT NOT NULL, target TEXT NOT NULL, parameters_json TEXT NOT NULL, requester TEXT NOT NULL, status TEXT NOT NULL CHECK(status IN ('pending','executing','approved','rejected','expired','failed')), created_at TEXT NOT NULL, expires_at TEXT NOT NULL, decided_by TEXT NOT NULL DEFAULT '', decided_at TEXT, result TEXT NOT NULL DEFAULT '');
         CREATE INDEX mcp_proposals_status_expiry_idx ON mcp_proposals(status, expires_at);`,
		`ALTER TABLE users ADD COLUMN last_totp_step INTEGER NOT NULL DEFAULT -1;`,
		// Staff are stored as viewers with a flag, so the users table is not rebuilt.
		`ALTER TABLE users ADD COLUMN staff INTEGER NOT NULL DEFAULT 0 CHECK(staff IN (0,1));`,
		// Effects chosen for an offline player; given once on their next login.
		`CREATE TABLE effect_queue(id TEXT PRIMARY KEY, server_id TEXT NOT NULL, player_uuid TEXT NOT NULL, player_name TEXT NOT NULL DEFAULT '', effect TEXT NOT NULL, seconds INTEGER NOT NULL, level INTEGER NOT NULL, created_at TEXT NOT NULL, created_by TEXT NOT NULL, error TEXT NOT NULL DEFAULT '');
         CREATE INDEX effect_queue_player_idx ON effect_queue(server_id, player_uuid, created_at);`,
	}
	for n, sql := range migrations {
		version := n + 1
		if err := s.db.exec("BEGIN IMMEDIATE;"); err != nil {
			return err
		}
		rows, err := s.db.queryInt("SELECT COUNT(*) FROM schema_migrations WHERE version=?", int64(version))
		if err != nil {
			s.db.exec("ROLLBACK;")
			return err
		}
		if rows == 0 {
			if err := s.db.exec(sql); err != nil {
				s.db.exec("ROLLBACK;")
				return fmt.Errorf("sqlite migration %d: %w", version, err)
			}
			if err := s.db.execArgs("INSERT INTO schema_migrations(version, applied_at) VALUES(?,?)", int64(version), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
				s.db.exec("ROLLBACK;")
				return err
			}
		}
		if err := s.db.exec("COMMIT;"); err != nil {
			s.db.exec("ROLLBACK;")
			return err
		}
	}
	return nil
}

func (s *Store) importLegacyUsers() error {
	done, err := s.db.queryText("SELECT value FROM app_meta WHERE key=?", "legacy_users_json_imported")
	if err != nil {
		return err
	}
	if done != "" {
		return nil
	}
	path := filepath.Join(s.dir, "users.json")
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s.db.execArgs("INSERT OR REPLACE INTO app_meta(key,value) VALUES(?,?)", "legacy_users_json_imported", "none")
	}
	if err != nil {
		return err
	}
	var users map[string]User
	if err := json.Unmarshal(b, &users); err != nil {
		return fmt.Errorf("legacy users.json is invalid; it was left untouched: %w", err)
	}
	if err := s.db.exec("BEGIN IMMEDIATE;"); err != nil {
		return err
	}
	for name, u := range users {
		if u.Name == "" {
			u.Name = name
		}
		if u.Role != "owner" && u.Role != "viewer" {
			s.db.exec("ROLLBACK;")
			return fmt.Errorf("legacy user %q has unsupported role; users.json was left untouched", u.Name)
		}
		sealed, sealErr := s.sealTOTPSecret(u.TOTPSecret)
		if sealErr != nil {
			s.db.exec("ROLLBACK;")
			return sealErr
		}
		if err := s.db.execArgs(`INSERT INTO users(name,pass_hash,totp_secret,totp_enabled,role) VALUES(?,?,?,?,?) ON CONFLICT(name) DO NOTHING`, u.Name, u.PassHash, sealed, boolInt(u.TOTPEnabled), u.Role); err != nil {
			s.db.exec("ROLLBACK;")
			return err
		}
	}
	if err := s.db.execArgs("INSERT OR REPLACE INTO app_meta(key,value) VALUES(?,?)", "legacy_users_json_imported", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		s.db.exec("ROLLBACK;")
		return err
	}
	return s.db.exec("COMMIT;")
}

const totpCipherPrefix = "enc:v1:"

func (s *Store) loadTOTPKey() error {
	path := filepath.Join(s.dir, "totp.key")
	var key []byte
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err == nil {
		key = make([]byte, 32)
		if _, err = rand.Read(key); err == nil {
			_, err = f.Write(key)
		}
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(path)
			return fmt.Errorf("create TOTP encryption key: %w", err)
		}
	} else if errors.Is(err, os.ErrExist) {
		st, statErr := os.Lstat(path)
		if statErr != nil {
			return statErr
		}
		if !st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0 || st.Mode().Perm()&0o077 != 0 {
			return errors.New("TOTP key must be a regular file with permissions 0600 or stricter")
		}
		key, err = os.ReadFile(path)
		if err != nil {
			return err
		}
		if len(key) != 32 {
			return errors.New("TOTP key file has invalid length; restore the original key or perform a documented recovery")
		}
		if err := os.Chmod(path, 0o600); err != nil {
			return err
		}
	} else {
		return fmt.Errorf("open TOTP encryption key: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	s.totpAEAD, err = cipher.NewGCM(block)
	return err
}

func (s *Store) sealTOTPSecret(secret string) (string, error) {
	if secret == "" || strings.HasPrefix(secret, totpCipherPrefix) {
		return secret, nil
	}
	if s.totpAEAD == nil {
		return "", errors.New("TOTP encryption unavailable")
	}
	nonce := make([]byte, s.totpAEAD.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := s.totpAEAD.Seal(nonce, nonce, []byte(secret), []byte("mcpanel/totp/v1"))
	return totpCipherPrefix + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func (s *Store) openTOTPSecret(value string) (string, error) {
	if value == "" || !strings.HasPrefix(value, totpCipherPrefix) {
		return value, nil
	} // plaintext legacy values are migrated on open
	if s.totpAEAD == nil {
		return "", errors.New("TOTP encryption unavailable")
	}
	b, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(value, totpCipherPrefix))
	if err != nil || len(b) < s.totpAEAD.NonceSize()+s.totpAEAD.Overhead() {
		return "", errors.New("stored TOTP secret is corrupt")
	}
	nonce, ciphertext := b[:s.totpAEAD.NonceSize()], b[s.totpAEAD.NonceSize():]
	plain, err := s.totpAEAD.Open(nil, nonce, ciphertext, []byte("mcpanel/totp/v1"))
	if err != nil {
		return "", errors.New("could not decrypt stored TOTP secret; restore the matching key")
	}
	return string(plain), nil
}

func (s *Store) encryptExistingTOTPSecrets() error {
	rows, err := s.db.queryUserSecrets()
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.secret == "" {
			continue
		}
		if strings.HasPrefix(row.secret, totpCipherPrefix) {
			if _, err := s.openTOTPSecret(row.secret); err != nil {
				return fmt.Errorf("validate encrypted TOTP secret for user %q: %w", row.name, err)
			}
			continue
		}
		sealed, err := s.sealTOTPSecret(row.secret)
		if err != nil {
			return err
		}
		if err := s.db.execArgs("UPDATE users SET totp_secret=? WHERE name=?", sealed, row.name); err != nil {
			return err
		}
	}
	return nil
}

type userSecretRow struct{ name, secret string }

func boolInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}
func (s *Store) Get(name string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.db.queryUser(name)
	if err != nil {
		return User{}, false
	}
	r.TOTPSecret, err = s.openTOTPSecret(r.TOTPSecret)
	if err != nil {
		return User{}, false
	}
	if r.Role == "viewer" {
		staff, err := s.db.queryInt("SELECT staff FROM users WHERE name=?", name)
		if err != nil {
			return User{}, false
		}
		if staff == 1 {
			r.Role = "staff"
		}
	}
	return r, true
}

// Names lists all accounts in order.
func (s *Store) Names() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	all, err := s.db.queryText("SELECT COALESCE(group_concat(name, ','), '') FROM (SELECT name FROM users ORDER BY name)")
	if err != nil || all == "" {
		return nil, err
	}
	return strings.Split(all, ","), nil
}
func (s *Store) Put(u User) error {
	if !usernamePattern.MatchString(u.Name) || (u.Role != "owner" && u.Role != "viewer" && u.Role != "staff") || u.PassHash == "" {
		return errors.New("invalid user")
	}
	role, staff := u.Role, false
	if role == "staff" {
		role, staff = "viewer", true
	}
	sealed, err := s.sealTOTPSecret(u.TOTPSecret)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.db.exec("BEGIN IMMEDIATE;"); err != nil {
		return err
	}
	err = s.db.execArgs(`INSERT INTO users(name,pass_hash,totp_secret,totp_enabled,role,updated_at,staff) VALUES(?,?,?,?,?,?,?) ON CONFLICT(name) DO UPDATE SET pass_hash=excluded.pass_hash,totp_secret=excluded.totp_secret,totp_enabled=excluded.totp_enabled,role=excluded.role,updated_at=excluded.updated_at,staff=excluded.staff`, u.Name, u.PassHash, sealed, boolInt(u.TOTPEnabled), role, time.Now().UTC().Format(time.RFC3339Nano), boolInt(staff))
	if err == nil {
		err = s.db.execArgs("DELETE FROM sessions WHERE user_name=?", u.Name)
	}
	if err != nil {
		_ = s.db.exec("ROLLBACK;")
		return err
	}
	if err := s.db.exec("COMMIT;"); err != nil {
		_ = s.db.exec("ROLLBACK;")
		return err
	}
	return nil
}

// staffRole validates a staff or viewer account and returns the columns stored
// for it. Owners are managed only with the server command.
func staffRole(role string) (string, bool, bool) {
	if role == "staff" {
		return "viewer", true, true
	}
	if role == "viewer" {
		return "viewer", false, true
	}
	return "", false, false
}

// updateUserRow runs one targeted UPDATE for an existing non-owner account,
// then signs that account out in the same transaction. It never rewrites
// columns the caller did not change.
func (s *Store) updateUserRow(name, query string, args ...any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.db.exec("BEGIN IMMEDIATE;"); err != nil {
		return err
	}
	err := s.db.execArgs(query, args...)
	if err == nil {
		var n int64
		n, err = s.db.queryInt("SELECT changes()")
		if err == nil && n == 0 {
			err = errors.New("no such account")
		}
	}
	if err == nil {
		err = s.db.execArgs("DELETE FROM sessions WHERE user_name=?", name)
	}
	if err != nil {
		_ = s.db.exec("ROLLBACK;")
		return err
	}
	if err := s.db.exec("COMMIT;"); err != nil {
		_ = s.db.exec("ROLLBACK;")
		return err
	}
	return nil
}

// SetPassword changes only the password of an existing account (owner
// included). Its role, authenticator and other fields are left as they are.
func (s *Store) SetPassword(name, passHash string) error {
	if !usernamePattern.MatchString(name) || passHash == "" {
		return errors.New("invalid user")
	}
	return s.updateUserRow(name,
		"UPDATE users SET pass_hash=?, updated_at=? WHERE name=?",
		passHash, time.Now().UTC().Format(time.RFC3339Nano), name)
}

// SetTOTP changes only the authenticator fields of an existing account (owner
// included) and forgets used login codes. Password and role are left as they are.
func (s *Store) SetTOTP(name, secret string, enabled bool) error {
	if !usernamePattern.MatchString(name) || (enabled && secret == "") {
		return errors.New("invalid user")
	}
	sealed, err := s.sealTOTPSecret(secret)
	if err != nil {
		return err
	}
	return s.updateUserRow(name,
		"UPDATE users SET totp_secret=?, totp_enabled=?, last_totp_step=-1, updated_at=? WHERE name=?",
		sealed, boolInt(enabled), time.Now().UTC().Format(time.RFC3339Nano), name)
}

// UpdateStaffUser changes the password and role of an existing staff or viewer
// account. It clears the authenticator only when resetTOTP is true, so an
// unrelated change cannot erase two-step login.
func (s *Store) UpdateStaffUser(name, role, passHash string, resetTOTP bool) error {
	if !usernamePattern.MatchString(name) || passHash == "" {
		return errors.New("invalid user")
	}
	storedRole, staff, ok := staffRole(role)
	if !ok {
		return errors.New("invalid user")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if resetTOTP {
		return s.updateUserRow(name,
			"UPDATE users SET pass_hash=?, role=?, staff=?, totp_secret='', totp_enabled=0, last_totp_step=-1, updated_at=? WHERE name=? AND role!='owner'",
			passHash, storedRole, boolInt(staff), now, name)
	}
	return s.updateUserRow(name,
		"UPDATE users SET pass_hash=?, role=?, staff=?, updated_at=? WHERE name=? AND role!='owner'",
		passHash, storedRole, boolInt(staff), now, name)
}

// DeleteUser removes a user and their sessions. The last owner cannot be deleted.
func (s *Store) DeleteUser(name string) error {
	u, ok := s.Get(name)
	if !ok {
		return errors.New("no such user")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.db.exec("BEGIN IMMEDIATE;"); err != nil {
		return err
	}
	err := s.db.execArgs("DELETE FROM sessions WHERE user_name=?", name)
	if err == nil {
		if u.Role == "owner" {
			// Atomic guard: delete an owner only while another owner exists.
			err = s.db.execArgs("DELETE FROM users WHERE name=? AND (SELECT COUNT(*) FROM users WHERE role='owner')>1", name)
		} else {
			err = s.db.execArgs("DELETE FROM users WHERE name=?", name)
		}
	}
	if err == nil {
		if _, qerr := s.db.queryUser(name); qerr == nil {
			err = errors.New("cannot delete the last owner")
		}
	}
	if err != nil {
		_ = s.db.exec("ROLLBACK;")
		return err
	}
	if err := s.db.exec("COMMIT;"); err != nil {
		_ = s.db.exec("ROLLBACK;")
		return err
	}
	return nil
}

// ResetTOTPStep forgets used login codes, for a new or removed authenticator. The
// codes of an old secret must not block the codes of a new one.
func (s *Store) ResetTOTPStep(user string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.execArgs("UPDATE users SET last_totp_step=-1 WHERE name=?", user)
}

// ConsumeTOTPStep atomically accepts a TOTP counter only once. It is safe across
// concurrent requests and process restarts because the counter is stored in SQLite.
func (s *Store) ConsumeTOTPStep(user string, step int64) (bool, error) {
	if step < 0 {
		return false, errors.New("invalid TOTP step")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.db.execArgs("UPDATE users SET last_totp_step=? WHERE name=? AND last_totp_step<?", step, user, step); err != nil {
		return false, err
	}
	n, err := s.db.queryInt("SELECT changes()")
	return n == 1, err
}

func (s *Store) SaveSession(tokenHash, user, role, csrf string, created, lastSeen, expires time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.execArgs(`INSERT INTO sessions(token_hash,user_name,role,csrf_token,created_at,last_seen_at,expires_at) VALUES(?,?,?,?,?,?,?)`, tokenHash, user, role, csrf, created.UTC().Format(time.RFC3339Nano), lastSeen.UTC().Format(time.RFC3339Nano), expires.UTC().Format(time.RFC3339Nano))
}

func (s *Store) ReadSession(tokenHash string) (user, role, csrf string, created, lastSeen, expires time.Time, found bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.querySession(tokenHash)
}

func (s *Store) TouchSession(tokenHash string, lastSeen, expires time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.execArgs(`UPDATE sessions SET last_seen_at=?,expires_at=? WHERE token_hash=?`, lastSeen.UTC().Format(time.RFC3339Nano), expires.UTC().Format(time.RFC3339Nano), tokenHash)
}

func (s *Store) DeleteSession(tokenHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.execArgs("DELETE FROM sessions WHERE token_hash=?", tokenHash)
}

func (s *Store) PurgeExpiredSessions(now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.execArgs("DELETE FROM sessions WHERE expires_at<=?", now.UTC().Format(time.RFC3339Nano))
}

func (s *Store) AddAuditEvent(at time.Time, actor, action, target, outcome, detail string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.execArgs(`INSERT INTO audit_events(occurred_at,actor,action,target,outcome,detail) VALUES(?,?,?,?,?,?)`, at.UTC().Format(time.RFC3339Nano), actor, action, target, outcome, detail)
}

// GetSetting returns a JSON-encoded setting value from SQLite.
func (s *Store) GetSetting(key string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	count, err := s.db.queryInt("SELECT COUNT(*) FROM settings WHERE key=?", key)
	if err != nil || count == 0 {
		return nil, count != 0, err
	}
	v, err := s.db.queryText("SELECT value_json FROM settings WHERE key=?", key)
	return []byte(v), err == nil, err
}

// PutSetting persists a JSON-compatible value in SQLite.
func (s *Store) PutSetting(key string, value any) error {
	if key == "" || len(key) > 128 {
		return errors.New("invalid setting key")
	}
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.execArgs("INSERT INTO settings(key,value_json,updated_at) VALUES(?,?,?) ON CONFLICT(key) DO UPDATE SET value_json=excluded.value_json,updated_at=excluded.updated_at", key, string(b), time.Now().UTC().Format(time.RFC3339Nano))
}

type ServerRecord struct {
	ID, Name, Unit, Directory, Source string
	Metadata                          any
}

// SyncServerRecords mirrors the effective server configuration into the relational
// servers table. The JSON setting remains the source for managed-instance loading.
func (s *Store) SyncServerRecords(records []ServerRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.db.exec("BEGIN IMMEDIATE;"); err != nil {
		return err
	}
	if err := syncServerRecordsTx(s.db, records); err != nil {
		_ = s.db.exec("ROLLBACK;")
		return err
	}
	if err := s.db.exec("COMMIT;"); err != nil {
		_ = s.db.exec("ROLLBACK;")
		return err
	}
	return nil
}

// SaveManagedInstances commits the managed-server setting and normalized server rows
// together, so a failed relational update cannot leave a newer JSON setting behind.
func (s *Store) SaveManagedInstances(value any, records []ServerRecord) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.db.exec("BEGIN IMMEDIATE;"); err != nil {
		return err
	}
	if err := s.db.execArgs("INSERT INTO settings(key,value_json,updated_at) VALUES('managed_instances',?,?) ON CONFLICT(key) DO UPDATE SET value_json=excluded.value_json,updated_at=excluded.updated_at", string(b), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		_ = s.db.exec("ROLLBACK;")
		return err
	}
	if err := syncServerRecordsTx(s.db, records); err != nil {
		_ = s.db.exec("ROLLBACK;")
		return err
	}
	if err := s.db.exec("COMMIT;"); err != nil {
		_ = s.db.exec("ROLLBACK;")
		return err
	}
	return nil
}

func syncServerRecordsTx(db *sqliteDB, records []ServerRecord) error {
	ids := make([]string, 0, len(records))
	seen := make(map[string]bool, len(records))
	for _, r := range records {
		if r.ID == "" || r.Name == "" || r.Unit == "" || r.Directory == "" || (r.Source != "config" && r.Source != "managed" && r.Source != "crafty") {
			return errors.New("invalid server record")
		}
		if !seen[r.ID] && (r.Source == "config" || r.Source == "managed") {
			seen[r.ID] = true
			ids = append(ids, r.ID)
		}
	}
	// Remove stale panel/config rows before upserting the current authoritative set.
	// The FK cascade removes only the local snapshot index; Restic snapshots remain untouched.
	deleteSQL := "DELETE FROM servers WHERE source IN ('config','managed')"
	if len(ids) > 0 {
		marks := strings.TrimRight(strings.Repeat("?,", len(ids)), ",")
		deleteSQL += " AND id NOT IN (" + marks + ")"
		args := make([]any, len(ids))
		for i, id := range ids {
			args[i] = id
		}
		if err := db.execArgs(deleteSQL, args...); err != nil {
			return err
		}
	} else if err := db.exec(deleteSQL); err != nil {
		return err
	}
	for _, r := range records {
		b, err := json.Marshal(r.Metadata)
		if err != nil {
			return err
		}
		if err := db.execArgs(`INSERT INTO servers(id,name,unit,directory,metadata_json,source,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,unit=excluded.unit,directory=excluded.directory,metadata_json=excluded.metadata_json,source=excluded.source,updated_at=excluded.updated_at`, r.ID, r.Name, r.Unit, r.Directory, string(b), r.Source, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	return nil
}

// RecordBackup stores a local index of a Restic snapshot. Restic remains the source
// of truth; this row is metadata for the panel and audit/reporting tools.
func (s *Store) RecordBackup(serverID, snapshotID string, metadata any, created time.Time) error {
	if serverID == "" || snapshotID == "" {
		return errors.New("invalid backup record")
	}
	b, err := json.Marshal(metadata)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.execArgs(`INSERT INTO backups(id,server_id,backend,snapshot_id,metadata_json,created_at) VALUES(?,?, 'restic',?,?,?) ON CONFLICT(id) DO UPDATE SET metadata_json=excluded.metadata_json,created_at=excluded.created_at`, snapshotID, serverID, snapshotID, string(b), created.UTC().Format(time.RFC3339Nano))
}

func (s *Store) DeleteBackupRecord(snapshotID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.execArgs("DELETE FROM backups WHERE snapshot_id=?", snapshotID)
}

func (s *Store) AddProposal(p Proposal) error {
	if p.ID == "" || p.Requester == "" || p.Target == "" || p.Operation == "" || !p.ExpiresAt.After(p.CreatedAt) {
		return errors.New("invalid proposal")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.db.exec("BEGIN IMMEDIATE;"); err != nil {
		return err
	}
	rollback := func(err error) error { _ = s.db.exec("ROLLBACK;"); return err }
	pending, err := s.db.queryInt("SELECT COUNT(*) FROM mcp_proposals WHERE status='pending' AND expires_at>?", p.CreatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return rollback(err)
	}
	if pending >= maxPendingProposals {
		return rollback(ErrProposalLimit)
	}
	cutoff := p.CreatedAt.Add(-proposalCooldown).UTC().Format(time.RFC3339Nano)
	recent, err := s.db.queryInt("SELECT COUNT(*) FROM mcp_proposals WHERE requester=? AND created_at>?", p.Requester, cutoff)
	if err != nil {
		return rollback(err)
	}
	if recent > 0 {
		return rollback(ErrProposalCooldown)
	}
	if err := s.db.execArgs(`INSERT INTO mcp_proposals(id,operation,target,parameters_json,requester,status,created_at,expires_at) VALUES(?,?,?,?,?,'pending',?,?)`, p.ID, p.Operation, p.Target, string(p.Parameters), p.Requester, p.CreatedAt.UTC().Format(time.RFC3339Nano), p.ExpiresAt.UTC().Format(time.RFC3339Nano)); err != nil {
		return rollback(err)
	}
	if err := s.db.exec("COMMIT;"); err != nil {
		_ = s.db.exec("ROLLBACK;")
		return err
	}
	return nil
}
func (s *Store) Proposals() ([]Proposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.queryProposals()
}
func (s *Store) Proposal(id string) (Proposal, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.db.queryProposal(id)
	if errors.Is(err, errNotFound) {
		return Proposal{}, false, nil
	}
	return p, err == nil, err
}

// BeginProposalDecision atomically changes a still-live pending proposal to executing/rejected/expired.
// It is the replay guard: only one caller can transition a proposal out of pending.
func (s *Store) BeginProposalDecision(id, actor, decision string, now time.Time) (Proposal, bool, error) {
	if decision != "executing" && decision != "rejected" && decision != "expired" {
		return Proposal{}, false, errors.New("invalid proposal transition")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.db.exec("BEGIN IMMEDIATE;"); err != nil {
		return Proposal{}, false, err
	}
	p, err := s.db.queryProposal(id)
	if err != nil {
		s.db.exec("ROLLBACK;")
		if errors.Is(err, errNotFound) {
			return Proposal{}, false, nil
		}
		return Proposal{}, false, err
	}
	if p.Status != "pending" {
		s.db.exec("ROLLBACK;")
		return p, false, nil
	}
	if !now.Before(p.ExpiresAt) {
		if err := s.db.execArgs("UPDATE mcp_proposals SET status='expired',decided_by=?,decided_at=? WHERE id=? AND status='pending'", actor, now.UTC().Format(time.RFC3339Nano), id); err != nil {
			s.db.exec("ROLLBACK;")
			return p, false, err
		}
		p.Status, p.DecidedBy, p.DecidedAt = "expired", actor, &now
		if err := s.db.exec("COMMIT;"); err != nil {
			s.db.exec("ROLLBACK;")
			return p, false, err
		}
		return p, true, nil
	}
	if err := s.db.execArgs("UPDATE mcp_proposals SET status=?,decided_by=?,decided_at=? WHERE id=? AND status='pending'", decision, actor, now.UTC().Format(time.RFC3339Nano), id); err != nil {
		s.db.exec("ROLLBACK;")
		return p, false, err
	}
	p.Status, p.DecidedBy, p.DecidedAt = decision, actor, &now
	if err := s.db.exec("COMMIT;"); err != nil {
		s.db.exec("ROLLBACK;")
		return p, false, err
	}
	return p, true, nil
}
func (s *Store) FinishProposal(id, status, result string) error {
	if status != "approved" && status != "failed" {
		return errors.New("invalid final proposal status")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.execArgs("UPDATE mcp_proposals SET status=?,result=? WHERE id=? AND status='executing'", status, result, id)
}

func timeParse(v string) (time.Time, error) { return time.Parse(time.RFC3339Nano, v) }
