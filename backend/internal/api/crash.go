package api

// Crash analyzer: reads the newest crash report and the end of the server log and
// turns common failures into short hints. It only reads files inside the server folder.

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"mcpanel/internal/mc"
)

type crashFinding struct {
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix"`
}

type crashOut struct {
	State       string         `json:"state,omitempty"`
	LatestCrash string         `json:"latestCrash,omitempty"`
	CrashTime   string         `json:"crashTime,omitempty"`
	Findings    []crashFinding `json:"findings"`
}

type crashRule struct {
	title string
	re    *regexp.Regexp
	fix   string
}

var crashRules = []crashRule{
	{
		title: "Wrong Java version",
		re:    regexp.MustCompile(`UnsupportedClassVersionError|compiled by a more recent version of the Java Runtime|Unsupported class file major version|requires Java [0-9]+`),
		fix:   "Install the Java version this Minecraft version needs, then pick it for this server on the Servers page (Edit server, Java).",
	},
	{
		title: "Not enough memory",
		re:    regexp.MustCompile(`OutOfMemoryError|insufficient memory for the Java Runtime Environment|Could not reserve enough space for .*heap`),
		fix:   "Raise the server's memory on the Servers page (Edit server), or lower view-distance and simulation-distance in Settings.",
	},
	{
		title: "Missing mod dependency",
		re:    regexp.MustCompile(`which is missing|Missing or unsupported mandatory dependencies|Missing dependencies?:|requires mod |Mod ID: '[^']+', Requested by|Mod .* requires .* of mod`),
		fix:   "Install the missing mod, or let the Mods page install it again: required Modrinth dependencies are now added automatically. For mods from other sites, download the dependency yourself.",
	},
	{
		title: "Mod incompatible with this server",
		re:    regexp.MustCompile(`Incompatible mods found|is not compatible with|requires minecraft|requires Minecraft|Wrong Minecraft version|Mod .* is for Minecraft`),
		fix:   "Use a version of the named mod that matches this Minecraft version and loader, or install the matching server version on the Servers page.",
	},
	{
		title: "Duplicate mod",
		re:    regexp.MustCompile(`Duplicate mods? found|Duplicate mod[: ]|duplicate mod file`),
		fix:   "Remove one of the duplicate mod files from the mods folder (Files page), then start the server again.",
	},
	{
		title: "A mod crashed the game (Mixin)",
		re:    regexp.MustCompile(`Mixin apply failed|InvalidInjectionException|MixinTransformerError|Critical injection failure|mixin.*failed`),
		fix:   "A mod is incompatible with this Minecraft version or another mod. The crash report names the mixin and mod near the top; remove or update that mod on the Mods page.",
	},
	{
		title: "Port already in use",
		re:    regexp.MustCompile(`FAILED TO BIND TO PORT|Address already in use|Perhaps a server is already running on that port|Is another instance of the server running`),
		fix:   "Another program is using the server port. Stop the other server or choose a different port; the panel now stops two servers from being set up on the same port.",
	},
	{
		title: "Minecraft EULA not accepted",
		re:    regexp.MustCompile(`(?i)You need to agree to the EULA|You must agree to the EULA|eula\.txt`),
		fix:   "Open eula.txt on the Files page, set eula=true, and start the server again.",
	},
	{
		title: "Server jar missing or damaged",
		re:    regexp.MustCompile(`Could not find or load main class|Invalid or corrupt jarfile|Unable to access jarfile|no main manifest attribute`),
		fix:   "The server jar is missing or damaged. Rebuild the server on the Servers page, or upload the jar again on the Files page.",
	},
	{
		title: "World data problem",
		re:    regexp.MustCompile(`(?i)Region file .*(corrupt|invalid)|ZipException|Failed to (load|read) (world|level|chunk)|Exception reading .*region|level\.dat.*(corrupt|invalid)`),
		fix:   "Restore the newest good backup on the Backups page. If it still fails, check the log for the world or chunk named in the message.",
	},
	{
		title: "No permission to read or write server files",
		re:    regexp.MustCompile(`Permission denied|Read-only file system|AccessDeniedException`),
		fix:   "Check that the server folder and its files belong to the user that runs the Minecraft service and are writable.",
	},
}

var (
	crashSignal = regexp.MustCompile(`Minecraft Crash Report|Encountered an unexpected exception|Exception in server tick loop|This crash report has been saved|Failed to start the minecraft server|crash report`)
	crashLine   = regexp.MustCompile(`(?:[A-Za-z_$][A-Za-z0-9_$]*\.)+(?:[A-Za-z0-9_$]*(?:Exception|Error))|FATAL|Encountered an unexpected exception`)
	crashCode   = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	crashSpaces = regexp.MustCompile(`\s+`)
)

func cleanCrashLine(s string) string {
	s = crashCode.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\r' || r == '\n' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(crashSpaces.ReplaceAllString(s, " "))
	if len(s) > 260 {
		s = s[:257] + "..."
	}
	return s
}

func firstCrashLine(text string, re *regexp.Regexp) (string, bool) {
	for _, line := range strings.Split(text, "\n") {
		if re.MatchString(line) {
			if c := cleanCrashLine(line); c != "" {
				return c, true
			}
		}
	}
	return "", false
}

// analyzeCrash checks the text of a crash report and log lines for known problems.
func analyzeCrash(text string) []crashFinding {
	out := []crashFinding{}
	if strings.TrimSpace(text) == "" {
		return out
	}
	for _, r := range crashRules {
		if line, ok := firstCrashLine(text, r.re); ok {
			out = append(out, crashFinding{Title: r.title, Detail: line, Fix: r.fix})
		}
	}
	if len(out) == 0 && crashSignal.MatchString(text) {
		detail := ""
		if line, ok := firstCrashLine(text, crashLine); ok {
			detail = line
		}
		out = append(out, crashFinding{
			Title:  "Server crashed",
			Detail: detail,
			Fix:    "Open the crash report in the crash-reports folder (Files page) and look for the first mod or class named near the top. Common causes are a mod for the wrong Minecraft version, a missing dependency, or too little memory.",
		})
	}
	return out
}

// latestCrashReport finds the newest crash-*.txt in crash-reports and reads up to 1 MB of it.
func latestCrashReport(dir string) (name string, when time.Time, text string, ok bool) {
	d, st, err := mc.OpenInside(dir, "crash-reports", os.O_RDONLY)
	if err != nil {
		return
	}
	defer d.Close()
	if !st.IsDir() {
		return
	}
	entries, err := d.ReadDir(-1)
	if err != nil {
		return
	}
	type candidate struct {
		name string
		at   time.Time
	}
	var list []candidate
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasPrefix(n, "crash-") || !strings.HasSuffix(n, ".txt") {
			continue
		}
		info, infoErr := e.Info()
		if infoErr != nil {
			continue
		}
		list = append(list, candidate{n, info.ModTime()})
	}
	sort.Slice(list, func(a, b int) bool { return list[a].at.After(list[b].at) })
	for _, c := range list {
		f, st, err := mc.OpenInside(dir, "crash-reports/"+c.name, os.O_RDONLY)
		if err != nil {
			continue
		}
		if !st.Mode().IsRegular() || st.Size() > 1<<20 {
			f.Close()
			continue
		}
		b, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
		f.Close()
		if err != nil || len(b) > 1<<20 {
			continue
		}
		return c.name, c.at, string(b), true
	}
	return
}

// crash reports what the newest crash report and the last log lines suggest, plus
// a hint when the service is failed even if nothing was logged.
func (s *Server) crash(w http.ResponseWriter, r *http.Request, _ ctx) {
	i := s.inst(w, r)
	if i == nil {
		return
	}
	st := s.statusOf(r, *i)
	out := crashOut{State: st.State, Findings: []crashFinding{}}
	var parts []string
	if name, when, text, ok := latestCrashReport(i.Dir); ok {
		out.LatestCrash = name
		out.CrashTime = when.UTC().Format(time.RFC3339)
		parts = append(parts, text)
	}
	logRel := i.LogFile
	if logRel == "" {
		logRel = "logs/latest.log"
	}
	if lines, err := mc.TailLog(i.Dir, logRel, 300); err == nil {
		parts = append(parts, strings.Join(lines, "\n"))
	}
	out.Findings = analyzeCrash(strings.Join(parts, "\n"))
	if st.State == "failed" && len(out.Findings) == 0 {
		out.Findings = append(out.Findings, crashFinding{
			Title: "The service is stopped with an error",
			Fix:   fmt.Sprintf("Open the log in Console & Logs, or the crash report in Files. After fixing the cause, press Start: the panel clears systemd's failed state and 3-crash start limit before starting %s.", i.Name),
		})
	}
	writeJSON(w, 200, out)
}
