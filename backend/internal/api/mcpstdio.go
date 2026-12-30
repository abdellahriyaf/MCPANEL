package api

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"sort"

	"mcpanel/internal/config"
	"mcpanel/internal/mc"
	"mcpanel/internal/profiles"
	"mcpanel/internal/restic"
)

// MCP over stdio (JSON-RPC, one message per line). It is meant to run as an SSH forced command:
//   command="mcpanel mcp-stdio -config /etc/mcpanel/config.json",restrict ssh-ed25519 AAAA...
// There is no network listener. Authentication is the SSH key. All tools are read-only.

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

var mcpTools = []map[string]any{
	tool("list_servers", "List configured Minecraft servers and whether each is running.", nil),
	tool("server_status", "Status of one server (state, memory, number of online players).", []string{"id"}),
	tool("tail_logs", "Counts of recent log lines by level and event type (max 200 lines). No log text.", []string{"id"}),
	tool("list_backups", "Backups available for a server.", []string{"id"}),
	tool("list_mods", "Mod files installed on a server.", []string{"id"}),
	proposalTool(),
}

func proposalTool() map[string]any {
	return map[string]any{
		"name":        "propose_action",
		"description": "Create a pending, expiring owner-approval proposal. This tool never executes the requested operation.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"operation": map[string]any{"type": "string", "enum": []string{"server.start", "server.stop", "server.restart"}},
				"target":    map[string]any{"type": "string", "description": "configured server id"},
			},
			"required":             []string{"operation", "target"},
			"additionalProperties": false,
		},
		"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false},
	}
}

func tool(name, desc string, req []string) map[string]any {
	props := map[string]any{}
	if req == nil {
		req = []string{} // JSON Schema rejects "required": null
	}
	if len(req) > 0 {
		props["id"] = map[string]string{"type": "string", "description": "server id"}
	}
	if name == "tail_logs" {
		props["lines"] = map[string]any{"type": "integer", "minimum": 1, "maximum": 200}
	}
	return map[string]any{"name": name, "description": desc, "inputSchema": map[string]any{"type": "object", "properties": props, "required": req, "additionalProperties": false}, "annotations": map[string]any{"readOnlyHint": true}}
}

// ServeStdio handles MCP requests until in is closed.
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), 64<<10)
	enc := json.NewEncoder(out)
	reply := func(id json.RawMessage, res any, err map[string]any) {
		m := map[string]any{"jsonrpc": "2.0", "id": id}
		if err != nil {
			m["error"] = err
		} else {
			m["result"] = res
		}
		enc.Encode(m)
	}
	for sc.Scan() {
		var q rpcReq
		if json.Unmarshal(sc.Bytes(), &q) != nil {
			reply(json.RawMessage("null"), nil, map[string]any{"code": -32700, "message": "parse error"})
			continue
		}
		switch q.Method {
		case "initialize":
			reply(q.ID, map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "mcpanel", "version": "0.x-pre"}}, nil)
		case "ping":
			reply(q.ID, map[string]any{}, nil)
		case "tools/list":
			reply(q.ID, map[string]any{"tools": mcpTools}, nil)
		case "tools/call":
			var p struct {
				Name string `json:"name"`
				Args struct {
					ID        string `json:"id"`
					Lines     int    `json:"lines"`
					Operation string `json:"operation"`
					Target    string `json:"target"`
				} `json:"arguments"`
			}
			if json.Unmarshal(q.Params, &p) != nil {
				reply(q.ID, nil, map[string]any{"code": -32602, "message": "invalid params"})
				continue
			}
			res, e := s.mcpCall(ctx, p.Name, p.Args.ID, p.Args.Lines, p.Args.Operation, p.Args.Target)
			if e != "" {
				reply(q.ID, map[string]any{"isError": true, "content": []map[string]string{{"type": "text", "text": e}}}, nil)
				continue
			}
			target := p.Args.ID
			if p.Name == "propose_action" {
				target = p.Args.Target
			}
			s.Audit.Log("mcp-ssh", "mcp."+p.Name, target, "ok", "")
			b, _ := json.Marshal(res)
			reply(q.ID, map[string]any{"content": []map[string]string{{"type": "text", "text": string(b)}}}, nil)
		default:
			if len(q.ID) > 0 { // notifications get no reply
				reply(q.ID, nil, map[string]any{"code": -32601, "message": "method not found"})
			}
		}
	}
	return sc.Err()
}

// Raw log lines and player details never leave the panel: players and mods can write
// anything into them, including secrets and instructions aimed at the AI.
var logLevelRe = regexp.MustCompile(`^\[[^\]]*\] \[[^\]]*/(INFO|WARN|ERROR|FATAL)\]`)

var mcpEventKinds = map[string]bool{"join": true, "leave": true, "chat": true, "death": true, "advancement": true, "started": true, "stopping": true}

// summarizeLog counts lines by level and by event type. It returns no text from the log.
func summarizeLog(lines []string, p profiles.Profile) map[string]any {
	levels, events := map[string]int{}, map[string]int{}
	for _, l := range lines {
		if m := logLevelRe.FindStringSubmatch(l); m != nil {
			levels[m[1]]++
		}
		if e, ok := profiles.ParseLogLine(p, l); ok {
			kind := e.Kind
			if !mcpEventKinds[kind] {
				kind = "other"
			}
			events[kind]++
		}
	}
	return map[string]any{"linesExamined": len(lines), "levels": levels, "events": events,
		"note": "Counts only. Read the log itself in the control panel."}
}

// mcpStatus is the status without host paths.
func (s *Server) mcpStatus(c context.Context, i config.Instance) statusOut {
	o := s.statusCtx(c, i)
	o.LogFile, o.CommandFifo = "", ""
	return o
}

func (s *Server) mcpCall(c context.Context, name, id string, lines int, operation, target string) (any, string) {
	if name == "propose_action" {
		p, err := s.CreateProposal(operation, target, "mcp-ssh")
		if err != nil {
			return nil, err.Error()
		}
		return map[string]any{"proposal": p, "executed": false, "message": "Proposal is pending. An owner must approve it in the control panel."}, ""
	}
	if name == "list_servers" {
		out := []statusOut{}
		for _, i := range s.instances() {
			out = append(out, s.mcpStatus(c, i))
		}
		return out, ""
	}
	for _, i := range s.instances() {
		if i.ID != id {
			continue
		}
		switch name {
		case "server_status":
			n, known, _ := onlineSummary(s.playersCtx(c, i))
			players := map[string]any{"known": known}
			if known {
				players["online"] = n
			}
			return map[string]any{"status": s.mcpStatus(c, i), "players": players}, ""
		case "tail_logs":
			if lines < 1 || lines > 200 {
				lines = 200
			}
			l, err := mc.TailLog(i.Dir, i.LogFile, lines)
			if err != nil {
				return nil, "log not available"
			}
			d, err := s.detection(i)
			if err != nil {
				return nil, "server profile not available"
			}
			return summarizeLog(l, d.Profile), ""
		case "list_backups":
			client, err := s.resticClient()
			if err != nil {
				return nil, "Restic backups are not configured"
			}
			l, err := client.Snapshots(c, serverTags(i)...)
			if err != nil {
				return nil, "backups not available"
			}
			sort.Slice(l, func(a, b int) bool { return l[a].Time.After(l[b].Time) })
			out := make([]backupOut, 0, len(l))
			for _, x := range l {
				out = append(out, mcpBackup(x))
			}
			return out, ""
		case "list_mods":
			d, err := s.detection(i)
			if err != nil {
				return nil, "server profile not available"
			}
			subdir := d.Profile.ModDirectory
			if subdir == "" {
				subdir = d.Profile.PluginDirectory
			}
			l, err := mc.ListJars(i.Dir, subdir)
			if err != nil {
				return nil, "mods or plugins not available"
			}
			return l, ""
		}
		return nil, "unknown tool"
	}
	return nil, "unknown server id"
}

// mcpBackup exposes only backup metadata, never Restic's host paths or tags.
func mcpBackup(x restic.Snapshot) backupOut {
	size := x.Summary.TotalBytesProcessed
	if size == 0 {
		size = x.Summary.DataAdded
	}
	return backupOut{Name: x.ShortID, ID: x.ID, Size: size, Time: x.Time}
}
