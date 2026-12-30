package api

import (
	"net/http"

	"mcpanel/internal/migration/crafty"
)

func (s *Server) craftyDryRun(w http.ResponseWriter, _ *http.Request, c ctx) {
	if c.Role != "owner" {
		writeErr(w, http.StatusForbidden, "owner role required")
		return
	}
	if s.Cfg.CraftyRoot == "" || s.Cfg.InstancesRoot == "" {
		writeErr(w, http.StatusServiceUnavailable, "Crafty migration requires craftyRoot (a staging copy) and instancesRoot")
		return
	}
	report, err := crafty.DryRun(s.Cfg.CraftyRoot, s.Cfg.InstancesRoot)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "migration dry run failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) craftyImport(w http.ResponseWriter, r *http.Request, c ctx) {
	if c.Role != "owner" {
		writeErr(w, http.StatusForbidden, "owner role required")
		return
	}
	if s.Cfg.CraftyRoot == "" || s.Cfg.InstancesRoot == "" {
		writeErr(w, http.StatusServiceUnavailable, "Crafty migration requires craftyRoot (a staging copy) and instancesRoot")
		return
	}
	var req struct {
		Source string `json:"source"`
		ID     string `json:"id"`
	}
	if !decode(w, r, &req) {
		return
	}
	report, err := crafty.DryRun(s.Cfg.CraftyRoot, s.Cfg.InstancesRoot)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "migration dry run failed: "+err.Error())
		return
	}
	var selected *crafty.Candidate
	for i := range report.Candidates {
		if report.Candidates[i].Source == req.Source {
			selected = &report.Candidates[i]
			break
		}
	}
	if selected == nil || !selected.Importable {
		writeErr(w, http.StatusUnprocessableEntity, "selected directory is not importable according to the current dry-run report")
		return
	}
	if req.ID == "" {
		req.ID = selected.ID
	}
	unlock := s.busyData(w)
	if unlock == nil {
		return
	}
	defer unlock()
	s.imu.Lock()
	defer s.imu.Unlock()
	dest, err := crafty.Import(r.Context(), s.Cfg.CraftyRoot, s.Cfg.InstancesRoot, req.Source, req.ID)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, "staged import failed: "+err.Error())
		return
	}
	s.Audit.Log(c.User, "crafty.migration.import", req.ID, "ok", "source="+req.Source+"; source_preserved=true; manual_service_adoption_required=true")
	writeJSON(w, http.StatusCreated, map[string]any{"destination": dest, "sourcePreserved": true, "registered": false, "serviceCreated": false, "message": "Server files were copied into a new staging directory. Review ownership and permissions, then configure/adopt a systemd unit manually; no server was started."})
}
