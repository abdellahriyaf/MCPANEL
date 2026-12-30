// Package curseforge searches CurseForge and downloads checked mod files.
// The API key is sent only to the API host, never to the download hosts.
package curseforge

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const maxJar = 128 << 20

// Maps and modpacks are zips and far larger than jars.
const maxZip = 2 << 30

type Client struct {
	Base      string
	AllowHost string // tests only
}

func New() *Client { return &Client{Base: "https://api.curseforge.com/v1"} }

var loaders = map[string]int{"forge": 1, "fabric": 4, "quilt": 5, "neoforge": 6}

type Mod struct {
	ID        int     `json:"id"`
	Name      string  `json:"name"`
	Summary   string  `json:"summary"`
	Downloads float64 `json:"downloadCount"`
}

type File struct {
	ID          int    `json:"id"`
	Name        string `json:"fileName"`
	Date        string `json:"fileDate"`
	URL         string `json:"downloadUrl"`
	Size        int64  `json:"fileLength"`
	ReleaseType int    `json:"releaseType"`
	Hashes      []struct {
		Value string `json:"value"`
		Algo  int    `json:"algo"`
	} `json:"hashes"`
	Deps []struct {
		ModID    int `json:"modId"`
		Relation int `json:"relationType"`
	} `json:"dependencies"`
}

// Required lists the mods this file cannot run without.
func (f *File) Required() []int {
	var out []int
	for _, d := range f.Deps {
		if d.Relation == 3 {
			out = append(out, d.ModID)
		}
	}
	return out
}

func (c *Client) get(ctx context.Context, key, path string, q url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", c.Base+path+"?"+q.Encode(), nil)
	if err != nil {
		return errors.New("invalid request")
	}
	req.Header.Set("x-api-key", key)
	req.Header.Set("Accept", "application/json")
	hc := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := hc.Do(req)
	if err != nil {
		return errors.New("CurseForge is unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return errors.New("CurseForge refused the API key")
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("CurseForge returned %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
}

func filter(mcVersion, loader string) (url.Values, error) {
	if loader == "" && mcVersion != "" { // plugins, datapacks, maps: no mod loader
		return url.Values{"gameVersion": {mcVersion}}, nil
	}
	n, ok := loaders[strings.ToLower(loader)]
	if !ok || mcVersion == "" {
		return nil, errors.New("CurseForge mods need a Forge, Fabric, Quilt or NeoForge server with a known Minecraft version")
	}
	return url.Values{"gameVersion": {mcVersion}, "modLoaderType": {strconv.Itoa(n)}}, nil
}

func (c *Client) Search(ctx context.Context, key, query, mcVersion, loader, sortField string, class, category, index int) ([]Mod, error) {
	q, err := filter(mcVersion, loader)
	if err != nil {
		return nil, err
	}
	for k, v := range map[string]string{"gameId": "432", "classId": strconv.Itoa(class), "searchFilter": query, "sortField": sortField, "index": strconv.Itoa(index), "sortOrder": "desc", "pageSize": "20"} {
		q.Set(k, v)
	}
	if category > 0 {
		q.Set("categoryId", strconv.Itoa(category))
	}
	var out struct {
		Data []Mod `json:"data"`
	}
	err = c.get(ctx, key, "/mods/search", q, &out)
	return out.Data, err
}

type Category struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	IsClass bool   `json:"isClass"`
}

// Categories lists the mod categories.
func (c *Client) Categories(ctx context.Context, key string, class int) ([]Category, error) {
	var out struct {
		Data []Category `json:"data"`
	}
	err := c.get(ctx, key, "/categories", url.Values{"gameId": {"432"}, "classId": {strconv.Itoa(class)}}, &out)
	return out.Data, err
}

// Name is the title of a mod, or "" if it cannot be read.
func (c *Client) Name(ctx context.Context, key string, mod int) string {
	var out struct {
		Data Mod `json:"data"`
	}
	if c.get(ctx, key, "/mods/"+strconv.Itoa(mod), url.Values{}, &out) != nil {
		return ""
	}
	return out.Data.Name
}

// Files lists the files of a mod that fit this server, newest first.
func (c *Client) Files(ctx context.Context, key string, mod int, mcVersion, loader string) ([]File, error) {
	q, err := filter(mcVersion, loader)
	if err != nil {
		return nil, err
	}
	q.Set("pageSize", "50")
	var out struct {
		Data []File `json:"data"`
	}
	if err := c.get(ctx, key, "/mods/"+strconv.Itoa(mod)+"/files", q, &out); err != nil {
		return nil, err
	}
	if len(out.Data) == 0 && strings.EqualFold(loader, "quilt") {
		return c.Files(ctx, key, mod, mcVersion, "fabric") // Quilt runs Fabric mods
	}
	sort.SliceStable(out.Data, func(i, j int) bool { return out.Data[i].Date > out.Data[j].Date })
	return out.Data, nil
}

// Latest is the newest release file for this server, or the newest of any kind.
func (c *Client) Latest(ctx context.Context, key string, mod int, mcVersion, loader string) (*File, error) {
	files, err := c.Files(ctx, key, mod, mcVersion, loader)
	if err != nil {
		return nil, err
	}
	for i := range files {
		if files[i].ReleaseType == 1 {
			return &files[i], nil
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("mod %d has no file for %s on %s", mod, mcVersion, loader)
	}
	return &files[0], nil
}

func (c *Client) hostOK(u *url.URL) bool {
	if c.AllowHost != "" {
		return u.Host == c.AllowHost
	}
	return u.Scheme == "https" && (u.Host == "edge.forgecdn.net" || u.Host == "mediafilez.forgecdn.net")
}

// Download saves the file into dir after checking it against CurseForge's SHA-1.
func (c *Client) Download(ctx context.Context, f *File, dir string) error {
	if f.URL == "" {
		return fmt.Errorf("the author of %s only allows downloading it from the CurseForge website; download it there and upload it on the Files page", f.Name)
	}
	want := ""
	for _, h := range f.Hashes {
		if h.Algo == 1 {
			want = h.Value
		}
	}
	limit := int64(maxJar)
	if strings.HasSuffix(f.Name, ".zip") {
		limit = maxZip
	}
	u, err := url.Parse(f.URL)
	if err != nil || !c.hostOK(u) || want == "" || f.Size > limit || f.Name != filepath.Base(f.Name) || !(strings.HasSuffix(f.Name, ".jar") || strings.HasSuffix(f.Name, ".zip")) {
		return errors.New("CurseForge returned an unusable file")
	}
	hc := http.Client{Timeout: 30 * time.Minute, CheckRedirect: func(r *http.Request, _ []*http.Request) error {
		if !c.hostOK(r.URL) {
			return errors.New("redirect to disallowed host")
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return errors.New("invalid download request")
	}
	resp, err := hc.Do(req)
	if err != nil {
		return errors.New("download failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download returned %d", resp.StatusCode)
	}
	out, err := os.OpenFile(filepath.Join(dir, f.Name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return errors.New("two files have the same name")
	}
	h := sha1.New()
	n, err := io.Copy(io.MultiWriter(out, h), io.LimitReader(resp.Body, limit+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil || n > limit || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want) {
		_ = os.Remove(out.Name())
		return errors.New("download failed its check; nothing was installed")
	}
	return nil
}

// File is one exact file of a mod, as a modpack list names it.
func (c *Client) File(ctx context.Context, key string, mod, file int) (*File, error) {
	var out struct {
		Data File `json:"data"`
	}
	err := c.get(ctx, key, "/mods/"+strconv.Itoa(mod)+"/files/"+strconv.Itoa(file), url.Values{}, &out)
	return &out.Data, err
}
