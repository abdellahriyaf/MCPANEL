package api

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"time"

	"mcpanel/internal/bridge"
)

func (s *Server) bridgeHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, 405, "POST required")
		return
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		writeErr(w, 403, "bridge listener accepts loopback connections only")
		return
	}
	token, err := bridge.LoadToken(s.Cfg.BridgeTokenFile)
	if err != nil {
		writeErr(w, 503, "Fabric bridge is not configured")
		return
	}
	if !bridge.VerifyToken(token, r.Header.Get("Authorization")) {
		writeErr(w, 401, "bridge authentication failed")
		return
	}
	var hb bridge.Heartbeat
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	d.DisallowUnknownFields()
	if err := d.Decode(&hb); err != nil {
		writeErr(w, 400, "invalid bridge message")
		return
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		writeErr(w, 400, "bridge body must contain exactly one JSON value")
		return
	}
	var instID, version string
	for _, i := range s.instances() {
		if i.ID == hb.ServerID {
			instID = i.ID
			if detected, err := s.detection(i); err == nil {
				version = detected.MinecraftVersion
			}
			break
		}
	}
	if instID == "" {
		writeErr(w, 403, "unknown bridge server")
		return
	}
	now := time.Now().UTC()
	if err := bridge.Validate(hb, now, instID, version); err != nil {
		writeErr(w, 422, err.Error())
		return
	}
	s.bridgeMu.Lock()
	if s.bridgeData == nil {
		s.bridgeData = map[string]bridge.Heartbeat{}
	}
	if prev, ok := s.bridgeData[instID]; ok && !hb.SentAt.After(prev.SentAt) {
		s.bridgeMu.Unlock()
		writeErr(w, 409, "duplicate or out-of-order heartbeat")
		return
	}
	s.bridgeData[instID] = hb
	s.bridgeMu.Unlock()
	writeJSON(w, 202, map[string]any{"accepted": true, "protocol": bridge.ProtocolVersion, "serverId": instID, "online": hb.Online})
}
