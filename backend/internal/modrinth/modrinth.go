// Package modrinth is a small read-only client for the Modrinth catalogue.
package modrinth

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Client struct {
	Base, UA  string
	AllowHost string // tests only: host[:port] allowed for downloads instead of cdn.modrinth.com
	HTTP      *http.Client
	mu        sync.Mutex
	cache     map[string]cached
}
type cached struct {
	at time.Time
	b  []byte
}

func New(ua string) *Client {
	return &Client{Base: "https://api.modrinth.com/v2", UA: ua, HTTP: &http.Client{Timeout: 10 * time.Second}, cache: map[string]cached{}}
}

type Hit struct {
	ProjectID   string   `json:"project_id"`
	Slug        string   `json:"slug"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Author      string   `json:"author"`
	Downloads   int      `json:"downloads"`
	IconURL     string   `json:"icon_url"`
	Categories  []string `json:"categories"`
	Compatible  *bool    `json:"compatible,omitempty"` // intentionally omitted for search results; install checks an exact version
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{2,64}$`)

func (c *Client) get(ctx context.Context, path string, q url.Values) ([]byte, error) {
	u := c.Base + path + "?" + q.Encode()
	c.mu.Lock()
	if e, ok := c.cache[u]; ok && time.Since(e.at) < 5*time.Minute {
		c.mu.Unlock()
		return e.b, nil
	}
	c.mu.Unlock()
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	req.Header.Set("User-Agent", c.UA)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, errors.New("catalogue unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("catalogue returned %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if len(c.cache) > 100 {
		c.cache = map[string]cached{}
	}
	c.cache[u] = cached{time.Now(), b}
	c.mu.Unlock()
	return b, nil
}

// Search finds mods; if mcVersion/loader are set results are filtered by them (compatibility check).
func (c *Client) Search(ctx context.Context, query, mcVersion, loader string, limit int) ([]Hit, error) {
	facets := [][]string{{"project_type:mod"}, {"server_side:required", "server_side:optional"}}
	if mcVersion != "" {
		facets = append(facets, []string{"versions:" + mcVersion})
	}
	if loader != "" {
		facets = append(facets, []string{"categories:" + loader})
	}
	fb, _ := json.Marshal(facets)
	b, err := c.get(ctx, "/search", url.Values{"query": {query}, "facets": {string(fb)}, "limit": {fmt.Sprint(limit)}})
	if err != nil {
		return nil, err
	}
	var r struct {
		Hits []Hit `json:"hits"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	// Search facets are discovery hints only. Modrinth's search index does not
	// prove a concrete version supports the exact loader. Compatibility is checked
	// by LatestVersion using the project's published game_versions and loaders.
	return r.Hits, nil
}

type Project struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Body        string `json:"body"`
	License     struct {
		ID string `json:"id"`
	} `json:"license"`
	GameVersions []string `json:"game_versions"`
	Loaders      []string `json:"loaders"`
	Downloads    int      `json:"downloads"`
	SourceURL    string   `json:"source_url"`
}

func (c *Client) Project(ctx context.Context, id string) (*Project, error) {
	if !idRe.MatchString(id) {
		return nil, errors.New("invalid project id")
	}
	b, err := c.get(ctx, "/project/"+url.PathEscape(id), url.Values{})
	if err != nil {
		return nil, err
	}
	var p Project
	return &p, json.Unmarshal(b, &p)
}

func Contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// ---- installation ----

type File struct {
	URL      string `json:"url"`
	Filename string `json:"filename"`
	Primary  bool   `json:"primary"`
	Size     int64  `json:"size"`
	Hashes   struct {
		SHA512 string `json:"sha512"`
	} `json:"hashes"`
}
type Dep struct {
	ProjectID string `json:"project_id"`
	Type      string `json:"dependency_type"`
}
type Version struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Number    string `json:"version_number"`
	Type      string `json:"version_type"`
	Files     []File `json:"files"`
	Deps      []Dep  `json:"dependencies"`
	Date      string `json:"date_published"`
	Downloads int    `json:"downloads"`
}

var (
	fileRe = regexp.MustCompile(`^[A-Za-z0-9_+(\[][A-Za-z0-9._+()\[\]@ -]{0,119}\.jar$`)
	zipRe  = regexp.MustCompile(`^[A-Za-z0-9._+()\[\] '-]{1,120}\.(zip|mrpack)$`)
	hexRe  = regexp.MustCompile(`^[0-9a-f]{128}$`)
)

func ValidJar(n string) bool { return fileRe.MatchString(n) && n != ".jar" }

// ValidFile accepts a mod or plugin jar, or a datapack zip.
func ValidFile(n string) bool { return ValidJar(n) || (zipRe.MatchString(n) && n[0] != '.') }

// Identify looks up installed files by SHA-512. Unknown files are left out.
func (c *Client) Identify(ctx context.Context, hashes []string) (map[string]Version, error) {
	body, _ := json.Marshal(map[string]any{"hashes": hashes, "algorithm": "sha512"})
	req, err := http.NewRequestWithContext(ctx, "POST", c.Base+"/version_files", strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UA)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, errors.New("catalogue unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("catalogue returned %d", resp.StatusCode)
	}
	out := map[string]Version{}
	return out, json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out)
}

// loaderTags lists the loaders whose files run on a server of the given loader.
func loaderTags(loader string) []string {
	switch loader {
	case "paper":
		return []string{"paper", "spigot", "bukkit"}
	case "quilt":
		return []string{"quilt", "fabric"}
	}
	return []string{loader}
}

// Versions lists the versions of a project that fit this Minecraft version and loader, newest first.
func (c *Client) Versions(ctx context.Context, project, mcVersion, loader string) ([]Version, error) {
	if !idRe.MatchString(project) {
		return nil, errors.New("invalid project id")
	}
	gv, _ := json.Marshal([]string{mcVersion})
	ld, _ := json.Marshal(loaderTags(loader))
	b, err := c.get(ctx, "/project/"+url.PathEscape(project)+"/version", url.Values{"game_versions": {string(gv)}, "loaders": {string(ld)}})
	if err != nil {
		return nil, err
	}
	var vs []Version
	if err := json.Unmarshal(b, &vs); err != nil {
		return nil, err
	}
	out := vs[:0]
	for _, v := range vs {
		if len(v.Files) > 0 {
			out = append(out, v)
		}
	}
	return out, nil
}

// clientOnly reports that the project says it does not run on servers. If the
// catalogue cannot say, the mod is allowed.
func (c *Client) clientOnly(ctx context.Context, project string) bool {
	b, err := c.get(ctx, "/project/"+url.PathEscape(project), nil)
	var p struct {
		ServerSide string `json:"server_side"`
	}
	return err == nil && json.Unmarshal(b, &p) == nil && p.ServerSide == "unsupported"
}

// LatestVersion returns the newest release (falling back to beta/alpha) for the exact Minecraft version and loader.
func (c *Client) LatestVersion(ctx context.Context, project, mcVersion, loader string) (*Version, error) {
	if idRe.MatchString(project) && c.clientOnly(ctx, project) {
		return nil, errors.New("this mod only works on players' computers, not on a server")
	}
	vs, err := c.Versions(ctx, project, mcVersion, loader)
	if err != nil {
		return nil, err
	}
	for _, want := range []string{"release", "beta", "alpha"} {
		for i := range vs {
			if vs[i].Type == want {
				return &vs[i], nil
			}
		}
	}
	return nil, errors.New("no version of this mod supports this server")
}

// Titles returns the names of projects, keyed by project id.
func (c *Client) Titles(ctx context.Context, ids []string) map[string]string {
	out := map[string]string{}
	if len(ids) == 0 {
		return out
	}
	j, _ := json.Marshal(ids)
	b, err := c.get(ctx, "/projects", url.Values{"ids": {string(j)}})
	if err != nil {
		return out
	}
	var ps []Project
	if json.Unmarshal(b, &ps) == nil {
		for _, p := range ps {
			out[p.ID] = p.Title
		}
	}
	return out
}

// Query is a filtered catalogue search.
type Query struct {
	Text, Kind, MCVersion, Loader, Category, Sort string
	Offset                                        int
}

// Find searches one kind of project (mod, plugin, datapack or modpack).
func (c *Client) Find(ctx context.Context, q Query) ([]Hit, int, error) {
	facets := [][]string{{"project_type:" + q.Kind}}
	if q.MCVersion != "" {
		facets = append(facets, []string{"versions:" + q.MCVersion})
	}
	if q.Kind != "datapack" {
		facets = append(facets, []string{"server_side:required", "server_side:optional"})
		if q.Loader != "" {
			var any []string
			for _, l := range loaderTags(q.Loader) {
				any = append(any, "categories:"+l)
			}
			facets = append(facets, any)
		}
	}
	if q.Category != "" {
		facets = append(facets, []string{"categories:" + q.Category})
	}
	fb, _ := json.Marshal(facets)
	b, err := c.get(ctx, "/search", url.Values{"query": {q.Text}, "facets": {string(fb)}, "index": {q.Sort}, "offset": {fmt.Sprint(q.Offset)}, "limit": {"20"}})
	if err != nil {
		return nil, 0, err
	}
	var r struct {
		Hits  []Hit `json:"hits"`
		Total int   `json:"total_hits"`
	}
	err = json.Unmarshal(b, &r)
	return r.Hits, r.Total, err
}

// Download fetches the primary file of v into dir (atomic rename) after verifying its SHA-512.
// Only https://cdn.modrinth.com is accepted unless the client is configured otherwise (tests).
func (c *Client) Download(ctx context.Context, v *Version, dir string) (string, []string, error) {
	var f *File
	for i := range v.Files {
		if v.Files[i].Primary || f == nil {
			f = &v.Files[i]
		}
	}
	if f == nil || !ValidFile(f.Filename) || !hexRe.MatchString(strings.ToLower(f.Hashes.SHA512)) {
		return "", nil, errors.New("catalogue returned an unusable file")
	}
	u, err := url.Parse(f.URL)
	if err != nil || !c.hostOK(u) {
		return "", nil, errors.New("download host is not allowed")
	}
	if f.Size > maxJar {
		return "", nil, errors.New("mod file is too large")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", f.URL, nil)
	if err != nil {
		return "", nil, errors.New("invalid download request")
	}
	req.Header.Set("User-Agent", c.UA)
	hc := *c.HTTP
	hc.Timeout = 2 * time.Minute
	hc.CheckRedirect = func(r *http.Request, _ []*http.Request) error {
		if !c.hostOK(r.URL) {
			return errors.New("redirect to disallowed host")
		}
		return nil
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", nil, errors.New("download failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", nil, fmt.Errorf("download returned %d", resp.StatusCode)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", nil, err
	}
	dirInfo, err := os.Lstat(dir)
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return "", nil, errors.New("mod directory is not a real directory")
	}
	tmp, err := os.CreateTemp(dir, ".dl-*")
	if err != nil {
		return "", nil, err
	}
	defer os.Remove(tmp.Name())
	h := sha512.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, maxJar+1))
	if err == nil && n <= maxJar {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil || n > maxJar {
		return "", nil, errors.New("download failed or too large")
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), f.Hashes.SHA512) {
		return "", nil, errors.New("file hash mismatch; nothing was installed")
	}
	dst := filepath.Join(dir, f.Filename)
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return "", nil, err
	}
	// Link is atomic and fails with EEXIST, avoiding an Lstat/Rename race that
	// could overwrite a concurrently-created mod or symlink.
	if err := os.Link(tmp.Name(), dst); err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", nil, errors.New("a file with this name is already installed")
		}
		return "", nil, err
	}
	var req2 []string
	for _, d := range v.Deps {
		if d.Type == "required" && d.ProjectID != "" {
			req2 = append(req2, d.ProjectID)
		}
	}
	return f.Filename, req2, nil
}

const maxJar = 128 << 20

func (c *Client) hostOK(u *url.URL) bool {
	if c.AllowHost != "" {
		return u.Host == c.AllowHost
	}
	return u.Scheme == "https" && u.Host == "cdn.modrinth.com"
}

// Fetch saves a Modrinth CDN file to dst, which must not exist, checking its SHA-512.
func (c *Client) Fetch(ctx context.Context, link, sha, dst string) error {
	u, err := url.Parse(link)
	if err != nil || !c.hostOK(u) {
		return errors.New("download host is not allowed")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", link, nil)
	if err != nil {
		return errors.New("invalid download request")
	}
	req.Header.Set("User-Agent", c.UA)
	hc := *c.HTTP
	hc.Timeout = 3 * time.Minute
	hc.CheckRedirect = func(r *http.Request, _ []*http.Request) error {
		if !c.hostOK(r.URL) {
			return errors.New("redirect to disallowed host")
		}
		return nil
	}
	resp, err := hc.Do(req)
	if err != nil {
		return errors.New("download failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download returned %d", resp.StatusCode)
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return errors.New("could not stage a file")
	}
	h := sha512.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxJar+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil || n > maxJar || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), sha) {
		return errors.New("a download failed its check")
	}
	return nil
}
