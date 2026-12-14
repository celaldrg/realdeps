// Package verdict turns registry facts into a block / warn / ok decision.
package verdict

import (
	"fmt"
	"strings"
	"time"

	"github.com/celaldrg/realdeps/internal/eco"
	"github.com/celaldrg/realdeps/internal/popular"
	"github.com/celaldrg/realdeps/internal/registry"
)

// Level orders how serious a result is.
type Level int

const (
	OK Level = iota
	Info
	Warn
	Block
)

func (l Level) String() string {
	return [...]string{"ok", "info", "warn", "block"}[l]
}

// MarshalText renders the level in JSON.
func (l Level) MarshalText() ([]byte, error) { return []byte(l.String()), nil }

// ParseLevel parses ok|info|warn|block|never.
func ParseLevel(s string) (Level, bool) {
	switch strings.ToLower(s) {
	case "ok":
		return OK, true
	case "info":
		return Info, true
	case "warn", "warning":
		return Warn, true
	case "block", "error":
		return Block, true
	case "never", "none":
		return Block + 1, true
	}
	return 0, false
}

// Finding is one reason behind a verdict.
type Finding struct {
	Level   Level  `json:"level"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Policy holds the thresholds.
type Policy struct {
	NewDays       int   `json:"new_days"`       // younger than this: warn
	BrandNewDays  int   `json:"brand_new_days"` // younger than this and obscure: block
	MinWeekly     int64 `json:"min_weekly"`     // npm/PyPI weekly downloads below this: low adoption
	MinTotal      int64 `json:"min_total"`      // crates/gems total downloads below this: low adoption
	TrustedWeekly int64 `json:"trusted_weekly"` // at or above: lookalike checks are skipped
	TrustedTotal  int64 `json:"trusted_total"`
}

// DefaultPolicy is tuned to stop hallucinations without flagging real projects.
func DefaultPolicy() Policy {
	return Policy{NewDays: 30, BrandNewDays: 7, MinWeekly: 100, MinTotal: 1000, TrustedWeekly: 5000, TrustedTotal: 100000}
}

// Result is the decision for one package.
type Result struct {
	Eco        eco.Ecosystem  `json:"ecosystem"`
	Name       string         `json:"name"`
	Level      Level          `json:"level"`
	Findings   []Finding      `json:"findings,omitempty"`
	Suggestion string         `json:"suggestion,omitempty"`
	Popular    int            `json:"popular_rank,omitempty"`
	Allowed    bool           `json:"allowed,omitempty"`
	Info       *registry.Info `json:"registry,omitempty"`
	Locations  []eco.Location `json:"locations,omitempty"`
}

func (r *Result) add(l Level, code, msg string) {
	r.Findings = append(r.Findings, Finding{l, code, msg})
	if l > r.Level {
		r.Level = l
	}
}

func plural(n int64, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%s %s", humanInt(n), many)
}

func humanInt(n int64) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func ago(d time.Duration) string {
	days := int(d.Hours() / 24)
	switch {
	case d < 2*time.Hour:
		return "less than 2 hours ago"
	case days < 1:
		return fmt.Sprintf("%d hours ago", int(d.Hours()))
	case days == 1:
		return "yesterday"
	}
	return fmt.Sprintf("%d days ago", days)
}

// Evaluate decides on one package. lookupErr is the registry error, if any.
func Evaluate(e eco.Ecosystem, name string, info registry.Info, lookupErr error, p Policy, now time.Time) Result {
	r := Result{Eco: e, Name: name}
	if lookupErr != nil {
		r.add(Info, "unverified", "could not reach "+e.Registry()+": "+shortErr(lookupErr))
		if m, ok := popular.Lookalike(e, name); ok {
			r.add(Warn, "lookalike", lookalikeMsg(m))
			r.Suggestion = m.Name
		}
		return r
	}
	r.Info = &info
	match, isLook := popular.Lookalike(e, name)
	if isLook {
		r.Suggestion = match.Name
	}
	trapInfo, hasTrap := binaryTraps[string(e)+":"+eco.Normalize(e, name)]
	if hasTrap {
		r.Suggestion = trapInfo.pkg
		isLook = false
	}
	if info.Unpublished {
		r.add(Block, "unpublished", "unpublished from npm: anyone can register the name again")
		return r
	}
	if !info.Exists {
		if e == eco.NPM && strings.HasPrefix(name, "@") {
			r.add(Warn, "not-found-scoped", "not on the public npm registry (private scope? add it to \"allow\" in .realdeps.json)")
			return r
		}
		msg := "does not exist on " + e.Registry() + ": a made-up name anyone can register (slopsquatting)"
		if isLook {
			msg = "does not exist on " + e.Registry() + "; it is one typo from " + quote(match.Name)
		}
		if hasTrap {
			msg = "does not exist on " + e.Registry() + "; the package you want is " + quote(trapInfo.pkg)
		}
		r.add(Block, "not-found", msg)
		return r
	}
	if strings.Contains(info.Latest, "-security") || strings.Contains(info.Repository, "security-holder") {
		r.add(Block, "security-holder", "removed by npm for malware; only a security placeholder is left")
		return r
	}
	if info.AllYanked {
		r.add(Block, "yanked", "every published release has been yanked")
	}

	weekly := info.DownloadsPeriod == "week"
	low, trusted := false, false
	if info.Downloads >= 0 {
		if weekly {
			low, trusted = info.Downloads < p.MinWeekly, info.Downloads >= p.TrustedWeekly
		} else {
			low, trusted = info.Downloads < p.MinTotal, info.Downloads >= p.TrustedTotal
		}
	}
	age := time.Duration(-1)
	// The Go proxy only knows tag times, not when a module first appeared, so
	// Go modules are judged on existence alone.
	if !info.Created.IsZero() && e != eco.Go {
		age = now.Sub(info.Created)
	}
	day := 24 * time.Hour
	isNew := age >= 0 && age < time.Duration(p.NewDays)*day
	brandNew := age >= 0 && age < time.Duration(p.BrandNewDays)*day
	obscure := low || info.Downloads < 0

	dlText := ""
	if info.Downloads >= 0 {
		if weekly {
			dlText = plural(info.Downloads, "download", "downloads") + " last week"
		} else {
			dlText = plural(info.Downloads, "download", "downloads") + " ever"
		}
	}

	switch {
	case brandNew && obscure:
		msg := "first published " + ago(age)
		if dlText != "" {
			msg += ", " + dlText
		}
		r.add(Block, "brand-new", msg+" (squatters register hallucinated names within days)")
	case isNew:
		r.add(Warn, "new", "first published "+ago(age))
	}
	if low {
		r.add(Warn, "low-adoption", "only "+dlText)
	}
	stub := info.Versions == 1 && (info.Latest == "0.0.0" || info.Latest == "0.0.1" || info.Latest == "v0.0.0")
	if isLook && !trusted {
		l := Warn
		if isNew || low || stub {
			l = Block
		}
		msg := lookalikeMsg(match)
		if stub {
			msg += "; its only release is an empty-looking " + info.Latest
		}
		r.add(l, "lookalike", msg)
	}
	if len(info.InstallScripts) > 0 && (isNew || low) {
		r.add(Block, "install-script", "runs a "+strings.Join(info.InstallScripts, "/")+" script on install and is new or barely used")
	}
	if hasTrap {
		r.add(Warn, "binary-trap", trapInfo.msg)
	}
	if info.Deprecated != "" {
		r.add(Warn, "deprecated", "deprecated: "+firstLine(info.Deprecated))
	}
	if info.Repository == "" && (isNew || low) {
		r.add(Warn, "no-source", "no source repository is linked")
	}
	return r
}

func lookalikeMsg(m popular.Match) string {
	switch m.Kind {
	case "separator":
		return "same letters as popular " + quote(m.Name) + " with different separators (#" + fmt.Sprint(m.Rank) + " most downloaded)"
	case "scope":
		return "puts popular " + quote(m.Name) + " under an unrelated scope"
	}
	edits := "1 edit"
	if m.Distance > 1 {
		edits = fmt.Sprintf("%d edits", m.Distance)
	}
	return "looks like popular " + quote(m.Name) + " (" + edits + " away, #" + fmt.Sprint(m.Rank) + " most downloaded)"
}

func quote(s string) string { return "\"" + s + "\"" }

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > 80 {
		s = s[:77] + "..."
	}
	return s
}

func shortErr(err error) string {
	s := err.Error()
	if len(s) > 120 {
		s = s[:117] + "..."
	}
	return s
}

type trap struct{ pkg, msg string }

// binaryTraps are registry names that match a popular tool's command but are
// a different, unrelated package (npx/uvx fetch these when the tool is missing).
// IsTrap reports whether name is a known command-name trap; such names are
// checked even when they are popular (people install them by mistake).
func IsTrap(e eco.Ecosystem, name string) bool {
	_, ok := binaryTraps[string(e)+":"+eco.Normalize(e, name)]
	return ok
}

var binaryTraps = map[string]trap{
	"npm:tsc":      {"typescript", "not TypeScript: npx tsc fetches this unrelated package; use npx -p typescript tsc"},
	"npm:tailwind": {"tailwindcss", "not Tailwind CSS: the real package is \"tailwindcss\""},
	"pypi:sklearn": {"scikit-learn", "not scikit-learn: \"sklearn\" is a deprecated stub; install \"scikit-learn\""},
	"pypi:pil":     {"pillow", "not Pillow: install \"pillow\" for \"import PIL\""},
	"pypi:cv2":     {"opencv-python", "not OpenCV: install \"opencv-python\" for \"import cv2\""},
	"pypi:yaml":    {"pyyaml", "not PyYAML: install \"pyyaml\" for \"import yaml\""},
	"pypi:bs4":     {"beautifulsoup4", "a stub: the real package for \"import bs4\" is \"beautifulsoup4\""},
	"pypi:dotenv":  {"python-dotenv", "not python-dotenv: install \"python-dotenv\" for \"import dotenv\""},
}
