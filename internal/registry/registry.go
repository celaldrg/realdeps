// Package registry looks packages up on npm, PyPI, crates.io, the Go module
// proxy and RubyGems using their public JSON APIs. No account or key needed.
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/celaldrg/realdeps/internal/eco"
)

// Info is what a registry knows about a package.
type Info struct {
	Exists          bool      `json:"exists"`
	Unpublished     bool      `json:"unpublished,omitempty"`
	Module          string    `json:"module,omitempty"` // Go: resolved module root
	Created         time.Time `json:"created,omitempty"`
	Latest          string    `json:"latest,omitempty"`
	LatestAt        time.Time `json:"latest_at,omitempty"`
	Downloads       int64     `json:"downloads"` // -1 when unknown
	DownloadsPeriod string    `json:"downloads_period,omitempty"`
	Versions        int       `json:"versions,omitempty"`
	Deprecated      string    `json:"deprecated,omitempty"`
	InstallScripts  []string  `json:"install_scripts,omitempty"`
	Repository      string    `json:"repository,omitempty"`
	AllYanked       bool      `json:"all_yanked,omitempty"`
}

// Endpoints are the base URLs of each registry API.
type Endpoints struct {
	NPM, NPMDownloads, PyPI, PyPIStats, Crates, GoProxy, Gems string
}

// DefaultEndpoints returns the public registries, overridable through
// REALDEPS_<NAME>_URL environment variables (useful for mirrors and tests).
func DefaultEndpoints() Endpoints {
	env := func(k, d string) string {
		if v := os.Getenv("REALDEPS_" + k + "_URL"); v != "" {
			return strings.TrimRight(v, "/")
		}
		return d
	}
	return Endpoints{
		NPM:          env("NPM", "https://registry.npmjs.org"),
		NPMDownloads: env("NPM_DOWNLOADS", "https://api.npmjs.org"),
		PyPI:         env("PYPI", "https://pypi.org"),
		PyPIStats:    env("PYPISTATS", "https://pypistats.org"),
		Crates:       env("CRATES", "https://crates.io"),
		GoProxy:      env("GOPROXY", "https://proxy.golang.org"),
		Gems:         env("GEMS", "https://rubygems.org"),
	}
}

// Client queries registries.
type Client struct {
	HTTP *http.Client
	E    Endpoints
	UA   string
}

// New returns a client for the default endpoints.
func New(version string) *Client {
	return &Client{
		HTTP: &http.Client{Timeout: 12 * time.Second},
		E:    DefaultEndpoints(),
		UA:   "realdeps/" + version + " (+https://github.com/celaldrg/realdeps)",
	}
}

// ErrStatus is returned for unexpected HTTP statuses.
type ErrStatus struct {
	URL  string
	Code int
}

func (e *ErrStatus) Error() string { return fmt.Sprintf("%s: HTTP %d", e.URL, e.Code) }

// getJSON fetches u into v. It returns found=false (and no error) for 404/410.
func (c *Client) getJSON(ctx context.Context, u string, v any) (found bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", c.UA)
	req.Header.Set("Accept", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return false, nil
	}
	if resp.StatusCode/100 != 2 {
		return false, &ErrStatus{u, resp.StatusCode}
	}
	if v == nil {
		return true, nil
	}
	if s, ok := v.(*string); ok {
		b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		*s = string(b)
		return true, err
	}
	return true, json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(v)
}

// Lookup returns registry facts for one package.
func (c *Client) Lookup(ctx context.Context, e eco.Ecosystem, name string) (Info, error) {
	switch e {
	case eco.NPM:
		return c.npm(ctx, name)
	case eco.PyPI:
		return c.pypi(ctx, name)
	case eco.Crates:
		return c.crates(ctx, name)
	case eco.Go:
		return c.goMod(ctx, name)
	case eco.Gems:
		return c.gems(ctx, name)
	}
	return Info{}, errors.New("unsupported ecosystem " + string(e))
}

func parseTime(s string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func npmEscape(name string) string { return strings.Replace(url.PathEscape(name), "%40", "@", 1) }

func (c *Client) npm(ctx context.Context, name string) (Info, error) {
	info := Info{Downloads: -1}
	var latest struct {
		Version    string            `json:"version"`
		Deprecated any               `json:"deprecated"`
		Scripts    map[string]string `json:"scripts"`
		Repository any               `json:"repository"`
	}
	found, err := c.getJSON(ctx, c.E.NPM+"/"+npmEscape(name)+"/latest", &latest)
	if err != nil {
		return info, err
	}
	var full struct {
		Time     map[string]any             `json:"time"`
		Versions map[string]json.RawMessage `json:"versions"`
	}
	if !found {
		// Distinguish "never existed" from "unpublished" (name free to re-register).
		ok, err := c.getJSON(ctx, c.E.NPM+"/"+npmEscape(name), &full)
		if err != nil || !ok {
			return info, err
		}
		if _, un := full.Time["unpublished"]; un || len(full.Versions) == 0 {
			info.Unpublished = true
			if s, ok := full.Time["created"].(string); ok {
				info.Created = parseTime(s)
			}
			return info, nil
		}
		info.Exists = true
		return info, nil
	}
	info.Exists = true
	info.Latest = latest.Version
	switch d := latest.Deprecated.(type) {
	case string:
		info.Deprecated = d
	case bool:
		if d {
			info.Deprecated = "deprecated"
		}
	}
	for _, s := range []string{"preinstall", "install", "postinstall"} {
		if latest.Scripts[s] != "" {
			info.InstallScripts = append(info.InstallScripts, s)
		}
	}
	switch r := latest.Repository.(type) {
	case string:
		info.Repository = r
	case map[string]any:
		if u, ok := r["url"].(string); ok {
			info.Repository = u
		}
	}
	var dl struct {
		Downloads int64 `json:"downloads"`
	}
	if ok, err := c.getJSON(ctx, c.E.NPMDownloads+"/downloads/point/last-week/"+name, &dl); err == nil && ok {
		info.Downloads, info.DownloadsPeriod = dl.Downloads, "week"
	}
	if info.Downloads >= 0 && info.Downloads < 20000 || info.Downloads < 0 {
		if ok, err := c.getJSON(ctx, c.E.NPM+"/"+npmEscape(name), &full); err == nil && ok {
			if s, ok := full.Time["created"].(string); ok {
				info.Created = parseTime(s)
			}
			if s, ok := full.Time[latest.Version].(string); ok {
				info.LatestAt = parseTime(s)
			}
			info.Versions = len(full.Versions)
		}
	}
	return info, nil
}

func (c *Client) pypi(ctx context.Context, name string) (Info, error) {
	info := Info{Downloads: -1}
	var doc struct {
		Info struct {
			Version     string            `json:"version"`
			ProjectURLs map[string]string `json:"project_urls"`
			HomePage    string            `json:"home_page"`
		} `json:"info"`
		Releases map[string][]struct {
			Upload string `json:"upload_time_iso_8601"`
			Yanked bool   `json:"yanked"`
		} `json:"releases"`
	}
	found, err := c.getJSON(ctx, c.E.PyPI+"/pypi/"+url.PathEscape(name)+"/json", &doc)
	if err != nil || !found {
		return info, err
	}
	info.Exists = true
	info.Latest = doc.Info.Version
	files, yanked := 0, 0
	for _, fs := range doc.Releases {
		if len(fs) > 0 {
			info.Versions++
		}
		for _, f := range fs {
			files++
			if f.Yanked {
				yanked++
			}
			t := parseTime(f.Upload)
			if t.IsZero() {
				continue
			}
			if info.Created.IsZero() || t.Before(info.Created) {
				info.Created = t
			}
			if t.After(info.LatestAt) {
				info.LatestAt = t
			}
		}
	}
	info.AllYanked = files > 0 && yanked == files
	for k, v := range doc.Info.ProjectURLs {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "source") || strings.Contains(lk, "repo") || strings.Contains(lk, "code") ||
			strings.Contains(v, "github.com") || strings.Contains(v, "gitlab.com") || strings.Contains(v, "codeberg.org") {
			info.Repository = v
			break
		}
	}
	if info.Repository == "" && strings.Contains(doc.Info.HomePage, "github.com") {
		info.Repository = doc.Info.HomePage
	}
	var st struct {
		Data struct {
			LastWeek int64 `json:"last_week"`
		} `json:"data"`
	}
	sctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if ok, err := c.getJSON(sctx, c.E.PyPIStats+"/api/packages/"+eco.Normalize(eco.PyPI, name)+"/recent", &st); err == nil && ok {
		info.Downloads, info.DownloadsPeriod = st.Data.LastWeek, "week"
	}
	return info, nil
}

func (c *Client) crates(ctx context.Context, name string) (Info, error) {
	info := Info{Downloads: -1}
	var doc struct {
		Crate struct {
			Created    string `json:"created_at"`
			Downloads  int64  `json:"downloads"`
			MaxVersion string `json:"max_version"`
			Updated    string `json:"updated_at"`
			Repository string `json:"repository"`
		} `json:"crate"`
		Versions []struct {
			Yanked bool `json:"yanked"`
		} `json:"versions"`
	}
	found, err := c.getJSON(ctx, c.E.Crates+"/api/v1/crates/"+url.PathEscape(name), &doc)
	if err != nil || !found {
		return info, err
	}
	info.Exists = true
	info.Created = parseTime(doc.Crate.Created)
	info.LatestAt = parseTime(doc.Crate.Updated)
	info.Latest = doc.Crate.MaxVersion
	info.Downloads, info.DownloadsPeriod = doc.Crate.Downloads, "total"
	info.Repository = doc.Crate.Repository
	info.Versions = len(doc.Versions)
	y := 0
	for _, v := range doc.Versions {
		if v.Yanked {
			y++
		}
	}
	info.AllYanked = len(doc.Versions) > 0 && y == len(doc.Versions)
	return info, nil
}

// goEscape applies the module proxy's case encoding (Upper -> !lower).
func goEscape(p string) string {
	var b strings.Builder
	for _, r := range p {
		if unicode.IsUpper(r) {
			b.WriteByte('!')
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func semverLess(a, b string) bool {
	pa, pb := semParts(a), semParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] < pb[i]
		}
	}
	return a < b
}

func semParts(v string) [3]int {
	v = strings.TrimPrefix(v, "v")
	v, _, _ = strings.Cut(v, "-")
	v, _, _ = strings.Cut(v, "+")
	var out [3]int
	for i, s := range strings.SplitN(v, ".", 3) {
		out[i], _ = strconv.Atoi(s)
	}
	return out
}

func (c *Client) goMod(ctx context.Context, path string) (Info, error) {
	info := Info{Downloads: -1}
	p := path
	for tries := 0; tries < 5 && strings.Count(p, "/") >= 1; tries++ {
		var latest struct {
			Version string `json:"Version"`
			Time    string `json:"Time"`
		}
		found, err := c.getJSON(ctx, c.E.GoProxy+"/"+goEscape(p)+"/@latest", &latest)
		if err != nil {
			return info, err
		}
		if found {
			info.Exists = true
			info.Module = p
			info.Latest = latest.Version
			info.LatestAt = parseTime(latest.Time)
			info.Repository = "https://" + p
			var list string
			if ok, err := c.getJSON(ctx, c.E.GoProxy+"/"+goEscape(p)+"/@v/list", &list); err == nil && ok {
				vs := strings.Fields(list)
				info.Versions = len(vs)
				if len(vs) > 0 {
					sort.Slice(vs, func(i, j int) bool { return semverLess(vs[i], vs[j]) })
					// The earliest tag can be unservable (e.g. a v2 tag without /v2 go.mod); try a few.
					for _, v := range vs[:min(3, len(vs))] {
						var first struct {
							Time string `json:"Time"`
						}
						if ok, err := c.getJSON(ctx, c.E.GoProxy+"/"+goEscape(p)+"/@v/"+goEscape(v)+".info", &first); err == nil && ok {
							if t := parseTime(first.Time); !t.IsZero() {
								info.Created = t
								break
							}
						}
					}
				}
			}
			return info, nil
		}
		i := strings.LastIndex(p, "/")
		p = p[:i]
		if strings.HasPrefix(p, "github.com/") && strings.Count(p, "/") < 2 {
			break
		}
	}
	return info, nil
}

func (c *Client) gems(ctx context.Context, name string) (Info, error) {
	info := Info{Downloads: -1}
	var doc struct {
		Downloads  int64  `json:"downloads"`
		Version    string `json:"version"`
		VersionAt  string `json:"version_created_at"`
		SourceCode string `json:"source_code_uri"`
		Homepage   string `json:"homepage_uri"`
	}
	found, err := c.getJSON(ctx, c.E.Gems+"/api/v1/gems/"+url.PathEscape(name)+".json", &doc)
	if err != nil || !found {
		return info, err
	}
	info.Exists = true
	info.Downloads, info.DownloadsPeriod = doc.Downloads, "total"
	info.Latest = doc.Version
	info.LatestAt = parseTime(doc.VersionAt)
	info.Repository = doc.SourceCode
	if info.Repository == "" && strings.Contains(doc.Homepage, "github.com") {
		info.Repository = doc.Homepage
	}
	if doc.Downloads < 200000 {
		var vs []struct {
			Created string `json:"created_at"`
		}
		if ok, err := c.getJSON(ctx, c.E.Gems+"/api/v1/versions/"+url.PathEscape(name)+".json", &vs); err == nil && ok && len(vs) > 0 {
			info.Versions = len(vs)
			info.Created = parseTime(vs[len(vs)-1].Created)
		}
	}
	return info, nil
}
