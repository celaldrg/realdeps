// Package report renders results as text, JSON or SARIF.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/celaldrg/realdeps/internal/eco"
	"github.com/celaldrg/realdeps/internal/scan"
	"github.com/celaldrg/realdeps/internal/verdict"
)

// Meta describes the run.
type Meta struct {
	Version  string
	Files    int
	Docs     int
	Duration time.Duration
	Verbose  bool
	Color    bool
	Quiet    bool
}

// UseColor decides whether w is a color terminal.
func UseColor(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	if os.Getenv("FORCE_COLOR") != "" || os.Getenv("CLICOLOR_FORCE") != "" {
		return true
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

type palette struct{ red, yellow, green, dim, bold, cyan, reset string }

func pal(on bool) palette {
	if !on {
		return palette{}
	}
	return palette{"\x1b[1;31m", "\x1b[1;33m", "\x1b[32m", "\x1b[2m", "\x1b[1m", "\x1b[36m", "\x1b[0m"}
}

func loc(l eco.Location) string {
	if l.Line > 0 {
		return fmt.Sprintf("%s:%d", l.File, l.Line)
	}
	return l.File
}

// Text writes the human report.
func Text(w io.Writer, rs []verdict.Result, m Meta) {
	p := pal(m.Color)
	s := scan.Summarize(rs)
	if !m.Quiet {
		head := fmt.Sprintf("realdeps %s", m.Version)
		var parts []string
		if m.Files > 0 {
			parts = append(parts, fmt.Sprintf("%d manifests", m.Files))
		}
		if m.Docs > 0 {
			parts = append(parts, fmt.Sprintf("%d docs/scripts", m.Docs))
		}
		if s.Total == 1 {
			parts = append(parts, "1 package")
		} else {
			parts = append(parts, fmt.Sprintf("%d packages", s.Total))
		}
		if m.Duration > 0 {
			parts = append(parts, fmt.Sprintf("%.1fs", m.Duration.Seconds()))
		}
		fmt.Fprintf(w, "%s%s%s %s· %s%s\n\n", p.bold, head, p.reset, p.dim, strings.Join(parts, " · "), p.reset)
	}
	nameW := 10
	for _, r := range rs {
		if (r.Level >= verdict.Warn || m.Verbose) && len(r.Name) > nameW {
			nameW = min(len(r.Name), 34)
		}
	}
	shown := 0
	for _, r := range rs {
		if r.Level < verdict.Warn && !m.Verbose {
			continue
		}
		shown++
		tag, col := "  OK ", p.green
		switch r.Level {
		case verdict.Block:
			tag, col = "BLOCK", p.red
		case verdict.Warn:
			tag, col = "WARN ", p.yellow
		case verdict.Info:
			tag, col = "INFO ", p.dim
		}
		where := ""
		if len(r.Locations) > 0 {
			where = loc(r.Locations[0])
			if len(r.Locations) > 1 {
				where += fmt.Sprintf(" (+%d)", len(r.Locations)-1)
			}
		}
		fmt.Fprintf(w, "  %s%s%s  %-6s  %s%-*s%s  %s%s%s\n", col, tag, p.reset, r.Eco, p.bold, nameW, r.Name, p.reset, p.dim, where, p.reset)
		ind := strings.Repeat(" ", 17)
		switch {
		case r.Popular > 0:
			fmt.Fprintf(w, "%s%stop %d package on %s%s\n", ind, p.dim, r.Popular, r.Eco.Registry(), p.reset)
		case r.Allowed:
			fmt.Fprintf(w, "%s%sallowed by .realdeps.json%s\n", ind, p.dim, p.reset)
		case len(r.Findings) == 0 && r.Info != nil:
			fmt.Fprintf(w, "%s%sexists, established%s\n", ind, p.dim, p.reset)
		}
		for _, f := range r.Findings {
			if f.Level < verdict.Warn && !m.Verbose && r.Level >= verdict.Warn {
				continue
			}
			fmt.Fprintf(w, "%s%s\n", ind, f.Message)
		}
		if r.Suggestion != "" && r.Level >= verdict.Warn {
			fmt.Fprintf(w, "%s%sdid you mean:%s %s%s%s\n", ind, p.cyan, p.reset, p.bold, r.Suggestion, p.reset)
		}
	}
	if shown > 0 {
		fmt.Fprintln(w)
	}
	if m.Quiet && s.Blocked == 0 && s.Warned == 0 {
		return
	}
	fmt.Fprintf(w, "  %s%d blocked%s · %s%d warning%s%s · %s%d ok%s\n", p.red, s.Blocked, p.reset, p.yellow, s.Warned, pl(s.Warned), p.reset, p.green, s.OK, p.reset)
}

func pl(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// JSON writes machine-readable output.
func JSON(w io.Writer, rs []verdict.Result, m Meta) error {
	if rs == nil {
		rs = []verdict.Result{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(map[string]any{
		"tool":    "realdeps",
		"version": m.Version,
		"summary": scan.Summarize(rs),
		"results": rs,
	})
}

// SARIF writes a SARIF 2.1.0 log for GitHub code scanning.
func SARIF(w io.Writer, rs []verdict.Result, m Meta) error {
	rules := map[string]bool{}
	var ruleList []map[string]any
	var results []map[string]any
	for _, r := range rs {
		if r.Level < verdict.Warn {
			continue
		}
		for _, f := range r.Findings {
			if f.Level < verdict.Warn {
				continue
			}
			id := "realdeps/" + f.Code
			if !rules[id] {
				rules[id] = true
				ruleList = append(ruleList, map[string]any{
					"id":               id,
					"shortDescription": map[string]string{"text": f.Code},
					"helpUri":          "https://github.com/celaldrg/realdeps#checks",
				})
			}
			level := "warning"
			if f.Level == verdict.Block {
				level = "error"
			}
			var locs []map[string]any
			for _, l := range r.Locations {
				pl := map[string]any{"artifactLocation": map[string]string{"uri": strings.TrimPrefix(l.File, "./")}}
				if l.Line > 0 {
					pl["region"] = map[string]int{"startLine": l.Line}
				}
				locs = append(locs, map[string]any{"physicalLocation": pl})
			}
			msg := fmt.Sprintf("%s package %q %s", r.Eco, r.Name, f.Message)
			if r.Suggestion != "" {
				msg += fmt.Sprintf(" (did you mean %q?)", r.Suggestion)
			}
			res := map[string]any{"ruleId": id, "level": level, "message": map[string]string{"text": msg}}
			if len(locs) > 0 {
				res["locations"] = locs
			}
			results = append(results, res)
		}
	}
	if results == nil {
		results = []map[string]any{}
	}
	if ruleList == nil {
		ruleList = []map[string]any{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(map[string]any{
		"$schema": "https://json.schemastore.org/sarif-2.1.0.json",
		"version": "2.1.0",
		"runs": []map[string]any{{
			"tool": map[string]any{"driver": map[string]any{
				"name": "realdeps", "version": m.Version, "informationUri": "https://github.com/celaldrg/realdeps", "rules": ruleList,
			}},
			"results": results,
		}},
	})
}
