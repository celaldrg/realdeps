package verdict

import (
	"errors"
	"testing"
	"time"

	"github.com/celaldrg/realdeps/internal/eco"
	"github.com/celaldrg/realdeps/internal/registry"
)

var now = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func codes(r Result) map[string]Level {
	m := map[string]Level{}
	for _, f := range r.Findings {
		m[f.Code] = f.Level
	}
	return m
}

func TestEvaluate(t *testing.T) {
	p := DefaultPolicy()
	day := 24 * time.Hour
	cases := []struct {
		name  string
		e     eco.Ecosystem
		pkg   string
		info  registry.Info
		err   error
		level Level
		code  string
	}{
		{"missing", eco.PyPI, "huggingface-cli", registry.Info{}, nil, Block, "not-found"},
		{"missing scoped", eco.NPM, "@acme/internal", registry.Info{}, nil, Warn, "not-found-scoped"},
		{"unpublished", eco.NPM, "gone", registry.Info{Unpublished: true}, nil, Block, "unpublished"},
		{"brand new obscure", eco.NPM, "fresh-thing", registry.Info{Exists: true, Created: now.Add(-3 * day), Downloads: 12, DownloadsPeriod: "week", Repository: "x"}, nil, Block, "brand-new"},
		{"new but used", eco.NPM, "fresh-hit", registry.Info{Exists: true, Created: now.Add(-3 * day), Downloads: 90000, DownloadsPeriod: "week", Repository: "x"}, nil, Warn, "new"},
		{"low adoption", eco.Crates, "tiny-crate", registry.Info{Exists: true, Created: now.Add(-900 * day), Downloads: 40, DownloadsPeriod: "total", Repository: "x"}, nil, Warn, "low-adoption"},
		{"typosquat new", eco.PyPI, "reqeusts", registry.Info{Exists: true, Created: now.Add(-20 * day), Downloads: 300, DownloadsPeriod: "week", Repository: "x"}, nil, Block, "lookalike"},
		{"lookalike old", eco.PyPI, "reqeusts", registry.Info{Exists: true, Created: now.Add(-2000 * day), Downloads: 300, DownloadsPeriod: "week", Repository: "x"}, nil, Warn, "lookalike"},
		{"install script", eco.NPM, "obscure-thing", registry.Info{Exists: true, Created: now.Add(-400 * day), Downloads: 5, DownloadsPeriod: "week", InstallScripts: []string{"postinstall"}, Repository: "x"}, nil, Block, "install-script"},
		{"security holder", eco.NPM, "lodahs", registry.Info{Exists: true, Latest: "0.0.1-security", Downloads: 9000, DownloadsPeriod: "week"}, nil, Block, "security-holder"},
		{"yanked", eco.Crates, "dead-crate", registry.Info{Exists: true, AllYanked: true, Downloads: 1e6, DownloadsPeriod: "total", Created: now.Add(-900 * day)}, nil, Block, "yanked"},
		{"healthy", eco.NPM, "some-real-lib", registry.Info{Exists: true, Created: now.Add(-900 * day), Downloads: 40000, DownloadsPeriod: "week", Repository: "x"}, nil, OK, ""},
		{"offline", eco.NPM, "some-real-lib", registry.Info{}, errors.New("dial tcp: timeout"), Info, "unverified"},
	}
	for _, c := range cases {
		r := Evaluate(c.e, c.pkg, c.info, c.err, p, now)
		if r.Level != c.level {
			t.Errorf("%s: level %v want %v (%+v)", c.name, r.Level, c.level, r.Findings)
		}
		if c.code != "" {
			if _, ok := codes(r)[c.code]; !ok {
				t.Errorf("%s: missing finding %s in %+v", c.name, c.code, r.Findings)
			}
		}
	}
}

func TestSuggestion(t *testing.T) {
	r := Evaluate(eco.PyPI, "python-dateutils", registry.Info{}, nil, DefaultPolicy(), now)
	if r.Suggestion != "python-dateutil" || r.Level != Block {
		t.Fatalf("got %+v", r)
	}
}

func TestParseLevel(t *testing.T) {
	if l, _ := ParseLevel("never"); l <= Block {
		t.Fatal("never must be above block")
	}
	if _, ok := ParseLevel("bogus"); ok {
		t.Fatal("bogus accepted")
	}
}

func TestBinaryTrap(t *testing.T) {
	r := Evaluate(eco.PyPI, "cv2", registry.Info{}, nil, DefaultPolicy(), now)
	if r.Level != Block || r.Suggestion != "opencv-python" {
		t.Fatalf("cv2: %+v", r)
	}
	r = Evaluate(eco.NPM, "tsc", registry.Info{Exists: true, Downloads: 900000, DownloadsPeriod: "week", Created: now.Add(-3000 * 24 * time.Hour), Repository: "x"}, nil, DefaultPolicy(), now)
	if r.Level != Warn || r.Suggestion != "typescript" {
		t.Fatalf("tsc: %+v", r)
	}
	if !IsTrap(eco.PyPI, "Sklearn") || IsTrap(eco.NPM, "typescript") {
		t.Fatal("IsTrap")
	}
}
