// Package testreg is a fake of every registry API realdeps talks to.
package testreg

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// Server serves canned registry answers and records request counts.
type Server struct {
	*httptest.Server
	hits atomic.Int64
}

// Start launches the fake and points realdeps at it through env vars.
func Start(t *testing.T) *Server {
	s := &Server{}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		body, ok := routes[r.URL.EscapedPath()]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	for _, k := range []string{"NPM", "NPM_DOWNLOADS", "PYPI", "PYPISTATS", "CRATES", "GOPROXY", "GEMS"} {
		t.Setenv("REALDEPS_"+k+"_URL", s.URL)
	}
	t.Setenv("REALDEPS_CACHE", t.TempDir()+"/cache.json")
	return s
}

var routes = map[string]string{
	// npm: an established package and a fresh obscure one with a postinstall script
	"/chalk-fork/latest":                          `{"version":"2.0.0","repository":{"url":"git+https://github.com/a/chalk-fork"}}`,
	"/downloads/point/last-week/chalk-fork":       `{"downloads":48000}`,
	"/fresh-agent-tool/latest":                    `{"version":"0.1.0","scripts":{"postinstall":"node setup.js"}}`,
	"/downloads/point/last-week/fresh-agent-tool": `{"downloads":9}`,
	"/fresh-agent-tool":                           `{"time":{"created":"2026-12-12T08:00:00Z","0.1.0":"2026-12-12T08:00:00Z"},"versions":{"0.1.0":{}}}`,
	"/@scope%2Fpkg/latest":                        `{"version":"1.0.0","repository":"https://github.com/s/p"}`,
	"/downloads/point/last-week/@scope/pkg":       `{"downloads":70000}`,
	"/gone-pkg":                                   `{"time":{"created":"2020-01-01T00:00:00Z","unpublished":{"time":"2024-01-01T00:00:00Z"}}}`,
	// PyPI
	"/pypi/fastapi-helpers-pro/json":           `{"info":{"version":"0.0.1","project_urls":{}},"releases":{"0.0.1":[{"upload_time_iso_8601":"2026-12-10T10:00:00.000000Z","yanked":false}]}}`,
	"/api/packages/fastapi-helpers-pro/recent": `{"data":{"last_week":3}}`,
	"/pypi/old-solid-lib/json":                 `{"info":{"version":"3.1","project_urls":{"Source":"https://github.com/o/s"}},"releases":{"1.0":[{"upload_time_iso_8601":"2015-01-01T00:00:00Z"}],"3.1":[{"upload_time_iso_8601":"2024-05-01T00:00:00Z"}]}}`,
	"/api/packages/old-solid-lib/recent":       `{"data":{"last_week":250000}}`,
	// crates
	"/api/v1/crates/tiny-crate": `{"crate":{"created_at":"2019-01-01T00:00:00Z","updated_at":"2019-02-01T00:00:00Z","downloads":64,"max_version":"0.1.0","repository":null},"versions":[{"yanked":false}]}`,
	// Go proxy: module root resolution from a sub-package
	"/github.com/!some!org/tool/@latest":        `{"Version":"v1.2.0","Time":"2023-03-01T00:00:00Z"}`,
	"/github.com/!some!org/tool/@v/list":        "v1.0.0\nv1.2.0\n",
	"/github.com/!some!org/tool/@v/v1.0.0.info": `{"Version":"v1.0.0","Time":"2021-01-01T00:00:00Z"}`,
	// RubyGems
	"/api/v1/gems/solid-gem.json": `{"downloads":5000000,"version":"2.0","version_created_at":"2024-01-01T00:00:00Z","source_code_uri":"https://github.com/g/s"}`,
}

// Hits is how many requests the fake has served.
func (s *Server) Hits() int64 { return s.hits.Load() }
