package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"mcpanel/internal/auth"
	"mcpanel/internal/bridge"
	"mcpanel/internal/config"
	"mcpanel/internal/mc"
	"mcpanel/internal/store"
)

var proposalOperations = map[string]bool{
	"server.start":   true,
	"server.stop":    true,
	"server.restart": true,
}

// CreateProposal is used only by the private stdio MCP transport. It persists a typed,
// expiring proposal; it never runs the requested operation.
func (s *Server) CreateProposal(operation, target, requester string) (store.Proposal, error) {
	if !proposalOperations[operation] {
		return store.Proposal{}, errProposalOperation
	}
	if strings.TrimSpace(requester) == "" {
		requester = "mcp-ssh"
	}
	found := false
	for _, i := range s.instances() {
		if i.ID == target {
			found = true
			break
		}
	}
	if !found {
		return store.Proposal{}, errProposalTarget
	}
	now := time.Now().UTC()
	p := store.Proposal{ID: auth.RandomToken(18), Operation: operation, Target: target, Parameters: json.RawMessage(`{}`), Requester: requester, Status: "pending", CreatedAt: now, ExpiresAt: now.Add(15 * time.Minute)}
	if err := s.Store.AddProposal(p); err != nil {
		return store.Proposal{}, err
	}
	s.Audit.Log(requester, "mcp.proposal.create", target, "pending", operation+" expires="+p.ExpiresAt.Format(time.RFC3339))
	return p, nil
}

var (
	errProposalOperation = &proposalError{"operation is not on the approval allowlist"}
	errProposalTarget    = &proposalError{"unknown server target"}
)

type proposalError struct{ message string }

func (e *proposalError) Error() string { return e.message }

func (s *Server) proposalList(w http.ResponseWriter, r *http.Request, c ctx) {
	if c.Role != "owner" {
		writeErr(w, 403, "owner role required")
		return
	}
	l, err := s.Store.Proposals()
	if err != nil {
		writeErr(w, 500, "could not read proposals")
		return
	}
	now := time.Now().UTC()
	for j := range l {
		if l[j].Status == "pending" && !now.Before(l[j].ExpiresAt) {
			p, changed, e := s.Store.BeginProposalDecision(l[j].ID, c.User, "expired", now)
			_ = p
			if e == nil && changed {
				s.Audit.Log(c.User, "mcp.proposal.expire", l[j].Target, "expired", l[j].Operation)
			}
			l[j].Status = "expired"
		}
	}
	writeJSON(w, 200, map[string]any{"proposals": l})
}
func (s *Server) proposalReject(w http.ResponseWriter, r *http.Request, c ctx) {
	if c.Role != "owner" {
		writeErr(w, 403, "owner role required")
		return
	}
	if !s.proposalDecision(w, r, c, false) {
		return
	}
}
func (s *Server) proposalApprove(w http.ResponseWriter, r *http.Request, c ctx) {
	if c.Role != "owner" {
		writeErr(w, 403, "owner role required")
		return
	}
	s.proposalDecision(w, r, c, true)
}
func (s *Server) proposalDecision(w http.ResponseWriter, r *http.Request, c ctx, approve bool) bool {
	id := r.PathValue("id")
	p, ok, err := s.Store.Proposal(id)
	if err != nil {
		writeErr(w, 500, "could not read proposal")
		return false
	}
	if !ok {
		writeErr(w, 404, "proposal not found")
		return false
	}
	if p.Status != "pending" {
		writeErr(w, 409, "proposal is no longer pending")
		return false
	}
	if !time.Now().Before(p.ExpiresAt) {
		_, _, _ = s.Store.BeginProposalDecision(id, c.User, "expired", time.Now())
		s.Audit.Log(c.User, "mcp.proposal.expire", p.Target, "expired", p.Operation)
		writeErr(w, 409, "proposal has expired")
		return false
	}
	var req struct {
		Code               string `json:"code"`
		AcknowledgePlayers bool   `json:"acknowledgePlayers"`
	}
	if approve && !decode(w, r, &req) {
		return false
	}
	if !approve {
		p, changed, err := s.Store.BeginProposalDecision(id, c.User, "rejected", time.Now().UTC())
		if err != nil {
			writeErr(w, 500, "could not reject proposal")
			return false
		}
		if !changed || p.Status != "rejected" {
			writeErr(w, 409, "proposal was already decided or expired")
			return false
		}
		s.Audit.Log(c.User, "mcp.proposal.reject", p.Target, "rejected", p.Operation)
		writeJSON(w, 200, map[string]any{"proposal": p})
		return true
	}
	if !proposalOperations[p.Operation] {
		writeErr(w, 422, "proposal operation is no longer allowed")
		return false
	}
	var targetInstance *config.Instance
	for _, i := range s.instances() {
		if i.ID == p.Target {
			copy := i
			targetInstance = &copy
			break
		}
	}
	if targetInstance == nil {
		writeErr(w, 422, "proposal target no longer exists")
		return false
	}
	if p.Operation == "server.stop" || p.Operation == "server.restart" {
		st, statusErr := s.Ctl.Status(r.Context(), targetInstance.Unit)
		if statusErr != nil || st.State != "active" {
			writeErr(w, 409, "server status is unavailable or it is not running; proposal was not executed")
			return false
		}
		if !s.playerGate(w, r, *targetInstance, req.AcknowledgePlayers) {
			return false
		}
	}
	// Lock first: a busy server must not use up the one-time code.
	unlock := s.busy(w, targetInstance.ID)
	if unlock == nil {
		return false
	}
	defer unlock()
	if approve {
		owner, found := s.Store.Get(c.User)
		if !found || owner.Role != "owner" || !owner.TOTPEnabled {
			writeErr(w, 403, "enable TOTP for the owner account before approving MCP proposals")
			return false
		}
		limitKey := "approve:" + owner.Name
		if s.Lim.Blocked(limitKey) {
			s.Audit.Log(c.User, "mcp.proposal.approve", p.Target, "denied", "too many wrong approval codes")
			writeErr(w, 429, "too many wrong approval codes; try again in a few minutes")
			return false
		}
		badCode := func(msg string) {
			s.Lim.FailWith(limitKey, 5, 15*time.Minute)
			s.Audit.Log(c.User, "mcp.proposal.approve", p.Target, "denied", "wrong approval code")
			writeErr(w, 401, msg)
		}
		step, valid := auth.MatchTOTPStep(owner.TOTPSecret, req.Code, time.Now())
		if !valid {
			badCode("a fresh one-time code is required to approve this proposal")
			return false
		}
		consumed, consumeErr := s.Store.ConsumeTOTPStep(owner.Name, step)
		if consumeErr != nil {
			writeErr(w, 500, "could not verify one-time approval code")
			return false
		}
		if !consumed {
			badCode("one-time approval code has already been used")
			return false
		}
		s.Lim.Reset(limitKey)
	}
	// Someone may have joined while the code was being checked or the lock awaited.
	// The proposal stays pending, so the owner can decide again.
	if (p.Operation == "server.stop" || p.Operation == "server.restart") && !s.playerGate(w, r, *targetInstance, req.AcknowledgePlayers) {
		return false
	}
	p, changed, err := s.Store.BeginProposalDecision(id, c.User, "executing", time.Now().UTC())
	if err != nil {
		writeErr(w, 500, "could not approve proposal")
		return false
	}
	if !changed || p.Status != "executing" {
		writeErr(w, 409, "proposal was already decided or expired")
		return false
	}
	var instFound bool
	var unit string
	for _, i := range s.instances() {
		if i.ID == p.Target {
			instFound = true
			unit = i.Unit
			break
		}
	}
	if !instFound {
		_ = s.Store.FinishProposal(id, "failed", "target removed before execution")
		s.Audit.Log(c.User, "mcp.proposal.execute", p.Target, "failed", "target removed")
		writeErr(w, 409, "proposal target no longer exists")
		return false
	}
	action := strings.TrimPrefix(p.Operation, "server.")
	st, stErr := s.Ctl.Status(r.Context(), unit)
	if stErr != nil || (action == "start" && st.State == "active") || (action == "stop" && st.State != "active") || (action == "restart" && st.State != "active") {
		_ = s.Store.FinishProposal(id, "failed", "server state changed or systemd status unavailable")
		s.Audit.Log(c.User, "mcp.proposal.execute", p.Target, "failed", "server state changed or status unavailable")
		writeErr(w, 409, "server state changed or could not be checked; proposal was not executed")
		return false
	}
	// Re-read the owner record immediately before the privileged side effect.
	ck, cookieErr := r.Cookie(cookieName)
	activeSession, sessionOK := s.Sess.Get(func() string {
		if cookieErr != nil {
			return ""
		}
		return ck.Value
	}())
	owner, stillOwner := s.Store.Get(c.User)
	if !sessionOK || activeSession.User != c.User || activeSession.Role != "owner" || !stillOwner || owner.Role != "owner" {
		_ = s.Store.FinishProposal(id, "failed", "owner authorization changed before execution")
		s.Audit.Log(c.User, "mcp.proposal.execute", p.Target, "denied", "owner authorization changed")
		writeErr(w, 403, "owner authorization changed; the action was not executed")
		return false
	}
	opCtx, cancel := context.WithTimeout(r.Context(), 70*time.Second)
	defer cancel()
	if err := s.Ctl.Do(opCtx, unit, action); err != nil {
		_ = s.Store.FinishProposal(id, "failed", "service manager rejected operation")
		s.Audit.Log(c.User, "mcp.proposal.execute", p.Target, "failed", p.Operation)
		writeErr(w, 502, "service manager rejected the approved operation")
		return false
	}
	if err := s.Store.FinishProposal(id, "approved", "operation executed"); err != nil {
		s.Audit.Log(c.User, "mcp.proposal.execute", p.Target, "uncertain", "operation executed but proposal result could not be saved")
		writeErr(w, 500, "operation executed but its final audit state could not be saved; do not retry")
		return false
	}
	s.Audit.Log(c.User, "mcp.proposal.approve", p.Target, "approved", p.Operation)
	s.Audit.Log(c.User, "mcp.proposal.execute", p.Target, "ok", p.Operation)
	p.Status = "approved"
	p.DecidedBy = c.User
	now := time.Now().UTC()
	p.DecidedAt = &now
	p.Result = "operation executed"
	writeJSON(w, 200, map[string]any{"proposal": p})
	return true
}

// playerGate refuses to stop or restart over players the owner has not acknowledged.
func (s *Server) playerGate(w http.ResponseWriter, r *http.Request, i config.Instance, acknowledged bool) bool {
	if acknowledged {
		return true
	}
	count, known, names := onlineSummary(s.playersCtx(r.Context(), i))
	if !known {
		writeJSON(w, 409, map[string]any{"error": "online player count could not be verified; explicitly acknowledge this risk to continue", "code": "players_unknown"})
		return false
	}
	if count > 0 {
		writeJSON(w, 409, map[string]any{"error": "players are online; notify them and explicitly acknowledge before continuing", "code": "players_online", "online": count, "players": names})
		return false
	}
	return true
}

// onlineSummary returns a count only when the server's ping or authenticated bridge
// supplied a current authoritative count. Log-derived estimates are intentionally not used.
func onlineSummary(info map[string]any) (int, bool, []string) {
	switch v := info["online"].(type) {
	case map[string]any:
		n, ok := v["online"].(int)
		if !ok {
			return 0, false, nil
		}
		names := []string{}
		if raw, ok := v["sample"].([]string); ok {
			names = append(names, raw...)
		}
		if raw, ok := info["livePlayers"].([]bridge.Player); ok {
			for _, p := range raw {
				names = append(names, p.Name)
			}
		}
		return n, true, names
	case *mc.Ping:
		if v == nil {
			return 0, false, nil
		}
		return v.Online, true, append([]string(nil), v.Sample...)
	case mc.Ping:
		return v.Online, true, append([]string(nil), v.Sample...)
	default:
		return 0, false, nil
	}
}
