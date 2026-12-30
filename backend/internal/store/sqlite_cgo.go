//go:build cgo

package store

/*
#cgo LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdlib.h>
static int bind_text_transient(sqlite3_stmt *s, int i, const char *v) {
    return sqlite3_bind_text(s, i, v, -1, SQLITE_TRANSIENT);
}
*/
import "C"
import (
	"errors"
	"fmt"
	"time"
	"unsafe"
)

var errNotFound = errors.New("not found")

type sqliteDB struct{ p *C.sqlite3 }

func openSQLite(path string) (*sqliteDB, error) {
	cp := C.CString(path)
	defer C.free(unsafe.Pointer(cp))
	var p *C.sqlite3
	rc := C.sqlite3_open_v2(cp, &p, C.SQLITE_OPEN_READWRITE|C.SQLITE_OPEN_CREATE|C.SQLITE_OPEN_FULLMUTEX, nil)
	if rc != C.SQLITE_OK {
		msg := "sqlite open failed"
		if p != nil {
			msg = C.GoString(C.sqlite3_errmsg(p))
			C.sqlite3_close(p)
		}
		return nil, fmt.Errorf("%s", msg)
	}
	if rc := C.sqlite3_busy_timeout(p, 5000); rc != C.SQLITE_OK {
		C.sqlite3_close(p)
		return nil, fmt.Errorf("sqlite busy timeout: %d", int(rc))
	}
	return &sqliteDB{p: p}, nil
}
func (d *sqliteDB) close() error {
	if d.p == nil {
		return nil
	}
	rc := C.sqlite3_close(d.p)
	if rc != C.SQLITE_OK {
		return fmt.Errorf("sqlite close: %s", C.GoString(C.sqlite3_errmsg(d.p)))
	}
	d.p = nil
	return nil
}
func (d *sqliteDB) exec(sql string) error {
	cs := C.CString(sql)
	defer C.free(unsafe.Pointer(cs))
	var msg *C.char
	rc := C.sqlite3_exec(d.p, cs, nil, nil, &msg)
	if rc != C.SQLITE_OK {
		m := C.GoString(C.sqlite3_errmsg(d.p))
		if msg != nil {
			m = C.GoString(msg)
			C.sqlite3_free(unsafe.Pointer(msg))
		}
		return fmt.Errorf("sqlite: %s", m)
	}
	return nil
}
func (d *sqliteDB) prepare(sql string) (*C.sqlite3_stmt, error) {
	cs := C.CString(sql)
	defer C.free(unsafe.Pointer(cs))
	var st *C.sqlite3_stmt
	if rc := C.sqlite3_prepare_v2(d.p, cs, -1, &st, nil); rc != C.SQLITE_OK {
		return nil, fmt.Errorf("sqlite: %s", C.GoString(C.sqlite3_errmsg(d.p)))
	}
	return st, nil
}
func bind(st *C.sqlite3_stmt, i int, v any) error {
	var rc C.int
	switch x := v.(type) {
	case string:
		c := C.CString(x)
		defer C.free(unsafe.Pointer(c))
		rc = C.bind_text_transient(st, C.int(i), c)
	case int64:
		rc = C.sqlite3_bind_int64(st, C.int(i), C.sqlite3_int64(x))
	case int:
		rc = C.sqlite3_bind_int64(st, C.int(i), C.sqlite3_int64(x))
	default:
		return fmt.Errorf("unsupported sqlite parameter type %T", v)
	}
	if rc != C.SQLITE_OK {
		return fmt.Errorf("sqlite bind: %d", int(rc))
	}
	return nil
}
func (d *sqliteDB) execArgs(sql string, args ...any) error {
	st, err := d.prepare(sql)
	if err != nil {
		return err
	}
	defer C.sqlite3_finalize(st)
	for i, v := range args {
		if err := bind(st, i+1, v); err != nil {
			return err
		}
	}
	rc := C.sqlite3_step(st)
	if rc != C.SQLITE_DONE {
		return fmt.Errorf("sqlite: %s", C.GoString(C.sqlite3_errmsg(d.p)))
	}
	return nil
}
func (d *sqliteDB) queryInt(sql string, args ...any) (int64, error) {
	st, err := d.prepare(sql)
	if err != nil {
		return 0, err
	}
	defer C.sqlite3_finalize(st)
	for i, v := range args {
		if err := bind(st, i+1, v); err != nil {
			return 0, err
		}
	}
	rc := C.sqlite3_step(st)
	if rc != C.SQLITE_ROW {
		if rc == C.SQLITE_DONE {
			return 0, nil
		}
		return 0, fmt.Errorf("sqlite: %s", C.GoString(C.sqlite3_errmsg(d.p)))
	}
	return int64(C.sqlite3_column_int64(st, 0)), nil
}
func (d *sqliteDB) queryText(sql string, args ...any) (string, error) {
	st, err := d.prepare(sql)
	if err != nil {
		return "", err
	}
	defer C.sqlite3_finalize(st)
	for i, v := range args {
		if err := bind(st, i+1, v); err != nil {
			return "", err
		}
	}
	rc := C.sqlite3_step(st)
	if rc == C.SQLITE_DONE {
		return "", nil
	}
	if rc != C.SQLITE_ROW {
		return "", fmt.Errorf("sqlite: %s", C.GoString(C.sqlite3_errmsg(d.p)))
	}
	p := C.sqlite3_column_text(st, 0)
	if p == nil {
		return "", nil
	}
	return C.GoString((*C.char)(unsafe.Pointer(p))), nil
}
func (d *sqliteDB) querySession(tokenHash string) (user, role, csrf string, created, lastSeen, expires time.Time, found bool, err error) {
	st, e := d.prepare("SELECT user_name,role,csrf_token,created_at,last_seen_at,expires_at FROM sessions WHERE token_hash=?")
	if e != nil {
		err = e
		return
	}
	defer C.sqlite3_finalize(st)
	if e = bind(st, 1, tokenHash); e != nil {
		err = e
		return
	}
	rc := C.sqlite3_step(st)
	if rc == C.SQLITE_DONE {
		return
	}
	if rc != C.SQLITE_ROW {
		err = fmt.Errorf("sqlite: %s", C.GoString(C.sqlite3_errmsg(d.p)))
		return
	}
	col := func(i int) string {
		p := C.sqlite3_column_text(st, C.int(i))
		if p == nil {
			return ""
		}
		return C.GoString((*C.char)(unsafe.Pointer(p)))
	}
	user, role, csrf = col(0), col(1), col(2)
	created, e = timeParse(col(3))
	if e != nil {
		err = e
		return
	}
	lastSeen, e = timeParse(col(4))
	if e != nil {
		err = e
		return
	}
	expires, e = timeParse(col(5))
	if e != nil {
		err = e
		return
	}
	found = true
	return
}

func (d *sqliteDB) queryUser(name string) (User, error) {
	st, err := d.prepare("SELECT name,pass_hash,totp_secret,totp_enabled,role,last_totp_step FROM users WHERE name=?")
	if err != nil {
		return User{}, err
	}
	defer C.sqlite3_finalize(st)
	if err := bind(st, 1, name); err != nil {
		return User{}, err
	}
	rc := C.sqlite3_step(st)
	if rc == C.SQLITE_DONE {
		return User{}, errNotFound
	}
	if rc != C.SQLITE_ROW {
		return User{}, fmt.Errorf("sqlite: %s", C.GoString(C.sqlite3_errmsg(d.p)))
	}
	col := func(i int) string {
		p := C.sqlite3_column_text(st, C.int(i))
		if p == nil {
			return ""
		}
		return C.GoString((*C.char)(unsafe.Pointer(p)))
	}
	return User{Name: col(0), PassHash: col(1), TOTPSecret: col(2), TOTPEnabled: C.sqlite3_column_int(st, 3) != 0, Role: col(4), LastTOTPStep: int64(C.sqlite3_column_int64(st, 5))}, nil
}
func (d *sqliteDB) queryUserSecrets() ([]userSecretRow, error) {
	st, err := d.prepare("SELECT name,totp_secret FROM users WHERE totp_secret<>''")
	if err != nil {
		return nil, err
	}
	defer C.sqlite3_finalize(st)
	var out []userSecretRow
	for {
		rc := C.sqlite3_step(st)
		if rc == C.SQLITE_DONE {
			break
		}
		if rc != C.SQLITE_ROW {
			return nil, fmt.Errorf("sqlite: %s", C.GoString(C.sqlite3_errmsg(d.p)))
		}
		col := func(i int) string {
			p := C.sqlite3_column_text(st, C.int(i))
			if p == nil {
				return ""
			}
			return C.GoString((*C.char)(unsafe.Pointer(p)))
		}
		out = append(out, userSecretRow{name: col(0), secret: col(1)})
	}
	return out, nil
}

func (d *sqliteDB) queryProposal(id string) (Proposal, error) {
	st, err := d.prepare("SELECT id,operation,target,parameters_json,requester,status,created_at,expires_at,decided_by,decided_at,result FROM mcp_proposals WHERE id=?")
	if err != nil {
		return Proposal{}, err
	}
	defer C.sqlite3_finalize(st)
	if err := bind(st, 1, id); err != nil {
		return Proposal{}, err
	}
	rc := C.sqlite3_step(st)
	if rc == C.SQLITE_DONE {
		return Proposal{}, errNotFound
	}
	if rc != C.SQLITE_ROW {
		return Proposal{}, fmt.Errorf("sqlite: %s", C.GoString(C.sqlite3_errmsg(d.p)))
	}
	col := func(i int) string {
		p := C.sqlite3_column_text(st, C.int(i))
		if p == nil {
			return ""
		}
		return C.GoString((*C.char)(unsafe.Pointer(p)))
	}
	p := Proposal{ID: col(0), Operation: col(1), Target: col(2), Parameters: []byte(col(3)), Requester: col(4), Status: col(5), DecidedBy: col(8), Result: col(10)}
	p.CreatedAt, _ = timeParse(col(6))
	p.ExpiresAt, _ = timeParse(col(7))
	if col(9) != "" {
		t, _ := timeParse(col(9))
		p.DecidedAt = &t
	}
	return p, nil
}
func (d *sqliteDB) queryQueuedEffects(serverID, uuid string) ([]QueuedEffect, error) {
	st, err := d.prepare("SELECT id,server_id,player_uuid,player_name,effect,seconds,level,created_at,created_by,error FROM effect_queue WHERE server_id=? AND (?='' OR player_uuid=?) ORDER BY created_at, id LIMIT 1000")
	if err != nil {
		return nil, err
	}
	defer C.sqlite3_finalize(st)
	for i, v := range []any{serverID, uuid, uuid} {
		if err := bind(st, i+1, v); err != nil {
			return nil, err
		}
	}
	col := func(i int) string {
		p := C.sqlite3_column_text(st, C.int(i))
		if p == nil {
			return ""
		}
		return C.GoString((*C.char)(unsafe.Pointer(p)))
	}
	var out []QueuedEffect
	for {
		rc := C.sqlite3_step(st)
		if rc == C.SQLITE_DONE {
			break
		}
		if rc != C.SQLITE_ROW {
			return nil, fmt.Errorf("sqlite: %s", C.GoString(C.sqlite3_errmsg(d.p)))
		}
		e := QueuedEffect{ID: col(0), ServerID: col(1), UUID: col(2), Name: col(3), Effect: col(4),
			Seconds: int(C.sqlite3_column_int64(st, 5)), Level: int(C.sqlite3_column_int64(st, 6)),
			CreatedBy: col(8), Error: col(9)}
		e.CreatedAt, _ = timeParse(col(7))
		out = append(out, e)
	}
	return out, nil
}

func (d *sqliteDB) queryProposals() ([]Proposal, error) {
	st, err := d.prepare("SELECT id FROM mcp_proposals ORDER BY created_at DESC LIMIT 250")
	if err != nil {
		return nil, err
	}
	defer C.sqlite3_finalize(st)
	var out []Proposal
	for {
		rc := C.sqlite3_step(st)
		if rc == C.SQLITE_DONE {
			break
		}
		if rc != C.SQLITE_ROW {
			return nil, fmt.Errorf("sqlite: %s", C.GoString(C.sqlite3_errmsg(d.p)))
		}
		id := C.GoString((*C.char)(unsafe.Pointer(C.sqlite3_column_text(st, 0))))
		p, e := d.queryProposal(id)
		if e != nil {
			return nil, e
		}
		out = append(out, p)
	}
	return out, nil
}
