package api

import (
	"net/http"

	"mcpanel/internal/auth"
	"mcpanel/internal/store"
)

// Owners are managed only with the server command, so the panel can never lock them out.

func (s *Server) userList(w http.ResponseWriter, _ *http.Request, _ ctx) {
	names, err := s.Store.Names()
	if err != nil {
		writeErr(w, 500, "could not list accounts")
		return
	}
	out := []map[string]string{}
	for _, n := range names {
		if u, ok := s.Store.Get(n); ok {
			out = append(out, map[string]string{"name": u.Name, "role": u.Role})
		}
	}
	writeJSON(w, 200, map[string]any{"users": out})
}

// userSave creates a staff or viewer account, or changes its password and role.
// Saving signs that account out everywhere.
func (s *Server) userSave(w http.ResponseWriter, r *http.Request, c ctx) {
	var req struct {
		Name     string `json:"name"`
		Password string `json:"password"`
		Role     string `json:"role"`
		New      bool   `json:"new"`
		ResetTwo bool   `json:"resetTwoStep"` // for a lost phone
	}
	if !decode(w, r, &req) {
		return
	}
	if req.Role != "staff" && req.Role != "viewer" {
		writeErr(w, 422, "choose staff or viewer")
		return
	}
	if len(req.Password) < 12 {
		writeErr(w, 422, "the password needs at least 12 characters")
		return
	}
	old, exists := s.Store.Get(req.Name)
	if exists && (old.Role == "owner" || req.New) {
		writeErr(w, 409, "that name is already used")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeErr(w, 422, err.Error())
		return
	}
	u := store.User{Name: req.Name, PassHash: hash, Role: req.Role, TOTPSecret: old.TOTPSecret, TOTPEnabled: old.TOTPEnabled}
	if req.ResetTwo {
		u.TOTPSecret, u.TOTPEnabled = "", false
	}
	if err := s.Store.Put(u); err != nil {
		writeErr(w, 422, "use a name of letters, digits, dot, dash or underscore")
		return
	}
	if req.ResetTwo {
		if err := s.Store.ResetTOTPStep(u.Name); err != nil {
			writeErr(w, 500, "could not save the account")
			return
		}
	}
	s.Audit.Log(c.User, "user.save", req.Name, "ok", req.Role)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) userDelete(w http.ResponseWriter, r *http.Request, c ctx) {
	name := r.PathValue("name")
	u, ok := s.Store.Get(name)
	if !ok || u.Role == "owner" {
		writeErr(w, 409, "that account cannot be removed here")
		return
	}
	if err := s.Store.DeleteUser(name); err != nil {
		writeErr(w, 500, "could not remove the account")
		return
	}
	s.Audit.Log(c.User, "user.delete", name, "ok", "")
	writeJSON(w, 200, map[string]bool{"ok": true})
}
