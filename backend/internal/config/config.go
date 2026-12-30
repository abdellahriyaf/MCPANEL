// Package config loads and validates the panel configuration.
package config

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type Instance struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Unit        string `json:"unit"`                  // systemd unit; only units listed here can ever be controlled
	Dir         string `json:"dir"`                   // absolute server directory
	LogFile     string `json:"logFile"`               // relative to Dir
	MCVersion   string `json:"mcVersion"`             // e.g. 1.21.1
	Loader      string `json:"loader"`                // fabric
	CommandFifo string `json:"commandFifo,omitempty"` // absolute path of the server stdin FIFO; empty = console input disabled
	BackupKeep  int    `json:"backupKeep,omitempty"`  // per-server override of the global retention (0 = use global)
	Managed     bool   `json:"managed,omitempty"`     // created from the panel (editable/deletable); false = defined in the config file
}

type Config struct {
	Listen             string     `json:"listen"`
	BridgeListen       string     `json:"bridgeListen,omitempty"`
	TrustedProxies     []string   `json:"trustedProxies,omitempty"`
	DataDir            string     `json:"dataDir"`
	AuditLog           string     `json:"auditLog"`
	SecureCookies      bool       `json:"secureCookies"`
	UserAgent          string     `json:"userAgent"`               // sent to Modrinth, required by their API rules
	BackupKeep         int        `json:"backupKeep"`              // newest N backups kept per instance (default 7)
	InstancesRoot      string     `json:"instancesRoot,omitempty"` // folder under which the panel may create servers; empty = creating servers from the UI is off
	ResticRepository   string     `json:"resticRepository,omitempty"`
	ResticPasswordFile string     `json:"resticPasswordFile,omitempty"`
	ResticBinary       string     `json:"resticBinary,omitempty"`
	ResticCacheDir     string     `json:"resticCacheDir,omitempty"`
	ResticKeepDaily    int        `json:"resticKeepDaily,omitempty"`
	ResticKeepWeekly   int        `json:"resticKeepWeekly,omitempty"`
	ResticKeepMonthly  int        `json:"resticKeepMonthly,omitempty"`
	BridgeTokenFile    string     `json:"bridgeTokenFile,omitempty"`
	CraftyRoot         string     `json:"craftyRoot,omitempty"`
	Instances          []Instance `json:"instances"`
	Dev                bool       `json:"-"`
}

var (
	loaderRe = regexp.MustCompile(`^[a-z0-9._-]{0,24}$`)
	idRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	unitRe   = regexp.MustCompile(`^[A-Za-z0-9@._-]{1,100}\.service$`)
	verRe    = regexp.MustCompile(`^([0-9]+(\.[0-9]+){1,2}(-(pre|rc|snapshot)-?[0-9]+)?|[0-9]{2}w[0-9]{2}[a-z])$`)
)

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("config: unexpected trailing JSON value")
		}
		return nil, fmt.Errorf("config: trailing data: %w", err)
	}
	if err := applyEnvironment(&c); err != nil {
		return nil, err
	}
	return &c, c.Validate()
}

// applyEnvironment provides explicit overrides for deployment automation. Secrets
// themselves remain file-backed; the application never accepts a Restic password
// directly in an environment variable.
func applyEnvironment(c *Config) error {
	stringsMap := map[string]*string{
		"MCPANEL_LISTEN": &c.Listen, "MCPANEL_DATA_DIR": &c.DataDir, "MCPANEL_AUDIT_LOG": &c.AuditLog,
		"MCPANEL_RESTIC_REPOSITORY": &c.ResticRepository, "MCPANEL_RESTIC_PASSWORD_FILE": &c.ResticPasswordFile,
		"MCPANEL_RESTIC_BINARY": &c.ResticBinary, "MCPANEL_RESTIC_CACHE_DIR": &c.ResticCacheDir,
		"MCPANEL_BRIDGE_TOKEN_FILE": &c.BridgeTokenFile, "MCPANEL_CRAFTY_ROOT": &c.CraftyRoot,
	}
	for name, dst := range stringsMap {
		if value, ok := os.LookupEnv(name); ok {
			*dst = value
		}
	}
	if value, ok := os.LookupEnv("MCPANEL_SECURE_COOKIES"); ok {
		b, err := strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("config: MCPANEL_SECURE_COOKIES: %w", err)
		}
		c.SecureCookies = b
	}
	ints := map[string]*int{"MCPANEL_BACKUP_KEEP": &c.BackupKeep, "MCPANEL_RESTIC_KEEP_DAILY": &c.ResticKeepDaily, "MCPANEL_RESTIC_KEEP_WEEKLY": &c.ResticKeepWeekly, "MCPANEL_RESTIC_KEEP_MONTHLY": &c.ResticKeepMonthly}
	for name, dst := range ints {
		if value, ok := os.LookupEnv(name); ok {
			n, err := strconv.Atoi(value)
			if err != nil {
				return fmt.Errorf("config: %s must be an integer", name)
			}
			*dst = n
		}
	}
	return nil
}

func (c *Config) Validate() error {
	if c.Listen == "" || c.DataDir == "" {
		return fmt.Errorf("config: listen and dataDir are required")
	}
	if c.BridgeListen == "" {
		c.BridgeListen = "127.0.0.1:8081"
	}
	bridgeHost, _, err := net.SplitHostPort(c.BridgeListen)
	if err != nil {
		return fmt.Errorf("config: bridgeListen must be a host:port address: %w", err)
	}
	bridgeIP := net.ParseIP(bridgeHost)
	if bridgeIP == nil || !bridgeIP.IsLoopback() {
		return fmt.Errorf("config: bridgeListen must bind to a loopback address")
	}
	for _, cidr := range c.TrustedProxies {
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			return fmt.Errorf("config: invalid trustedProxies CIDR %q", cidr)
		}
	}
	if !filepath.IsAbs(c.DataDir) || filepath.Clean(c.DataDir) != c.DataDir {
		return fmt.Errorf("config: dataDir must be a clean absolute path")
	}
	if !c.Dev && !c.SecureCookies {
		return fmt.Errorf("config: secureCookies must be true outside development mode; use a TLS reverse proxy")
	}
	if c.AuditLog == "" {
		c.AuditLog = filepath.Join(c.DataDir, "audit.log")
	} else if !filepath.IsAbs(c.AuditLog) || filepath.Clean(c.AuditLog) != c.AuditLog || hasParentSegment(c.AuditLog) {
		return fmt.Errorf("config: auditLog must be a clean absolute path")
	}
	if c.UserAgent == "" {
		c.UserAgent = "mcpanel/0.x-pre (self-hosted)"
	}
	if c.BackupKeep == 0 {
		c.BackupKeep = 7
	}
	if c.BackupKeep < 1 || c.BackupKeep > 200 {
		return fmt.Errorf("config: backupKeep must be 1-200")
	}
	if c.InstancesRoot != "" && (!filepath.IsAbs(c.InstancesRoot) || filepath.Clean(c.InstancesRoot) != c.InstancesRoot || strings.Contains(c.InstancesRoot, "..")) {
		return fmt.Errorf("config: instancesRoot must be a clean absolute path")
	}
	if (c.ResticRepository == "") != (c.ResticPasswordFile == "") {
		return fmt.Errorf("config: resticRepository and resticPasswordFile must be set together")
	}
	if c.ResticPasswordFile != "" && (!filepath.IsAbs(c.ResticPasswordFile) || filepath.Clean(c.ResticPasswordFile) != c.ResticPasswordFile || hasParentSegment(c.ResticPasswordFile)) {
		return fmt.Errorf("config: resticPasswordFile must be a clean absolute path")
	}
	if c.ResticCacheDir != "" && (!filepath.IsAbs(c.ResticCacheDir) || filepath.Clean(c.ResticCacheDir) != c.ResticCacheDir) {
		return fmt.Errorf("config: resticCacheDir must be a clean absolute path")
	}
	if c.ResticRepository != "" {
		if c.ResticKeepDaily == 0 {
			c.ResticKeepDaily = 7
		}
		if c.ResticKeepDaily < 0 || c.ResticKeepDaily > 365 || c.ResticKeepWeekly < 0 || c.ResticKeepWeekly > 104 || c.ResticKeepMonthly < 0 || c.ResticKeepMonthly > 120 || c.ResticKeepDaily+c.ResticKeepWeekly+c.ResticKeepMonthly == 0 {
			return fmt.Errorf("config: invalid Restic retention policy")
		}
	}
	for key, value := range map[string]string{"bridgeTokenFile": c.BridgeTokenFile, "craftyRoot": c.CraftyRoot} {
		if value != "" && (!filepath.IsAbs(value) || filepath.Clean(value) != value || strings.Contains(value, "..")) {
			return fmt.Errorf("config: %s must be a clean absolute path", key)
		}
	}
	seen := map[string]bool{}
	for _, i := range c.Instances {
		if err := ValidateInstance(i); err != nil {
			return err
		}
		if seen[i.ID] {
			return fmt.Errorf("config: duplicate instance id %q", i.ID)
		}
		seen[i.ID] = true
	}
	return nil
}

// ValidateInstance checks one server definition (used for the config file and for servers created in the panel).
func hasParentSegment(p string) bool {
	for _, part := range strings.Split(filepath.Clean(p), string(filepath.Separator)) {
		if part == ".." {
			return true
		}
	}
	return false
}

func validLoader(loader string) bool {
	// other server types (hybrids, proxies) run with the basic features only
	return loaderRe.MatchString(strings.ToLower(strings.TrimSpace(loader)))
}

func ValidateInstance(i Instance) error {
	switch {
	case !idRe.MatchString(i.ID):
		return fmt.Errorf("config: bad instance id %q (use a-z, 0-9, dashes; max 32)", i.ID)
	case !unitRe.MatchString(i.Unit):
		return fmt.Errorf("config: bad systemd unit %q", i.Unit)
	case !filepath.IsAbs(i.Dir) || filepath.Clean(i.Dir) != i.Dir || hasParentSegment(i.Dir):
		return fmt.Errorf("config: instance %s dir must be a clean absolute path", i.ID)
	case i.LogFile == "" || filepath.IsAbs(i.LogFile) || filepath.Clean(i.LogFile) != i.LogFile || hasParentSegment(i.LogFile):
		return fmt.Errorf("config: instance %s logFile must be a clean relative path without ..", i.ID)
	case i.Name == "" || len(i.Name) > 60:
		return fmt.Errorf("config: instance %s needs a name (<=60 chars)", i.ID)
	case i.MCVersion != "" && !verRe.MatchString(i.MCVersion):
		return fmt.Errorf("config: instance %s bad mcVersion", i.ID)
	case i.CommandFifo != "" && (!filepath.IsAbs(i.CommandFifo) || filepath.Clean(i.CommandFifo) != i.CommandFifo || hasParentSegment(i.CommandFifo)):
		return fmt.Errorf("config: instance %s commandFifo must be a clean absolute path", i.ID)
	case i.BackupKeep < 0 || i.BackupKeep > 200:
		return fmt.Errorf("config: instance %s backupKeep must be 0-200", i.ID)
	case !validLoader(i.Loader):
		return fmt.Errorf("config: instance %s has unsupported loader %q", i.ID, i.Loader)
	}
	return nil
}
