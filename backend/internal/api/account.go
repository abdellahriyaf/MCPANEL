package api

import (
	"net/http"
	"net/url"
	"sync"
	"time"

	"mcpanel/internal/auth"
)

// pendingTOTP holds a new secret until its owner proves the app shows its code.
var pendingTOTP sync.Map // user name to secret

// accountSave lets staff and viewers change their own password and authenticator.
// Every change asks for the current password and signs the account out.
func (s *Server) accountSave(w http.ResponseWriter, r *http.Request, c ctx) {
	var req struct {
		Action   string `json:"action"` // password, totp-start, totp-confirm, totp-off
		Password string `json:"password"`
		New      string `json:"new"`
		Code     string `json:"code"`
	}
	if !decode(w, r, &req) {
		return
	}
	u, ok := s.Store.Get(c.User)
	if !ok || u.Role == "owner" {
		writeErr(w, 409, "owner accounts are managed with the server command")
		return
	}
	key := "p:" + u.Name
	if s.Lim.Blocked(key) {
		writeErr(w, 429, "too many wrong attempts; try again in a few minutes")
		return
	}
	if len(req.Password) > 1024 || !auth.VerifyPassword(req.Password, u.PassHash) {
		s.Lim.Fail(key)
		writeErr(w, 403, "the current password is wrong")
		return
	}
	switch req.Action {
	case "password":
		if len(req.New) < 12 || len(req.New) > 1024 {
			writeErr(w, 422, "the new password needs at least 12 characters")
			return
		}
		hash, err := auth.HashPassword(req.New)
		if err != nil {
			writeErr(w, 422, err.Error())
			return
		}
		u.PassHash = hash
	case "totp-start":
		if u.TOTPEnabled {
			writeErr(w, 409, "two-step login is already on")
			return
		}
		secret := auth.NewTOTPSecret()
		pendingTOTP.Store(u.Name, secret)
		writeJSON(w, 200, map[string]string{"secret": secret, "link": "otpauth://totp/mcpanel:" + url.PathEscape(u.Name) + "?issuer=mcpanel&secret=" + secret})
		return
	case "totp-confirm":
		v, found := pendingTOTP.Load(u.Name)
		secret, _ := v.(string)
		if !found || !auth.VerifyTOTP(secret, req.Code, time.Now()) {
			s.Lim.Fail(key)
			writeErr(w, 422, "that code does not match; check the time on your phone")
			return
		}
		pendingTOTP.Delete(u.Name)
		u.TOTPSecret, u.TOTPEnabled = secret, true
	case "totp-off":
		u.TOTPSecret, u.TOTPEnabled = "", false
	default:
		writeErr(w, 400, "unknown action")
		return
	}
	if err := s.Store.Put(u); err != nil {
		writeErr(w, 500, "could not save the account")
		return
	}
	if req.Action == "totp-confirm" || req.Action == "totp-off" {
		if err := s.Store.ResetTOTPStep(u.Name); err != nil {
			writeErr(w, 500, "could not save the account")
			return
		}
	}
	s.Audit.Log(c.User, "account."+req.Action, u.Name, "ok", "")
	writeJSON(w, 200, map[string]bool{"signedOut": true})
}

func (s *Server) accountGet(w http.ResponseWriter, _ *http.Request, c ctx) {
	u, _ := s.Store.Get(c.User)
	writeJSON(w, 200, map[string]any{"name": u.Name, "role": u.Role, "twoStep": u.TOTPEnabled})
}
