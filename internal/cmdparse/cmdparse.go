// Package cmdparse finds the packages an install command would fetch.
//
// It understands npm, npx, pnpm, yarn, bun, pip, uv, uvx, pipx, poetry, pdm,
// cargo, go and gem/bundle command lines, including chains (&&, ;, |),
// sudo/env prefixes, "python -m pip" and line continuations.
package cmdparse

import (
	"path"
	"regexp"
	"strings"

	"github.com/celaldrg/realdeps/internal/eco"
)

// Hit is one package an install command refers to.
type Hit struct {
	Eco  eco.Ecosystem `json:"ecosystem"`
	Name string        `json:"name"`
	Tool string        `json:"tool"`
}

// Parse returns every registry package the shell command would install or run.
func Parse(command string) []Hit {
	var hits []Hit
	seen := map[string]bool{}
	for _, seg := range Segments(command) {
		for _, h := range parseSegment(seg) {
			k := eco.Key(h.Eco, h.Name)
			if !seen[k] && eco.ValidName(h.Eco, h.Name) {
				seen[k] = true
				hits = append(hits, h)
			}
		}
	}
	return hits
}

// Segments splits a shell string into simple commands, honoring quotes.
func Segments(s string) [][]string {
	var segs [][]string
	var cur []string
	var b strings.Builder
	inTok := false
	var q rune
	flush := func() {
		if inTok {
			cur = append(cur, b.String())
			b.Reset()
			inTok = false
		}
	}
	end := func() {
		flush()
		if len(cur) > 0 {
			segs = append(segs, cur)
			cur = nil
		}
	}
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		if q != 0 {
			switch {
			case c == q:
				q = 0
			case c == '\\' && q == '"' && i+1 < len(rs):
				i++
				b.WriteRune(rs[i])
			default:
				b.WriteRune(c)
			}
			continue
		}
		switch c {
		case '\'', '"':
			q = c
			inTok = true
		case '\\':
			if i+1 < len(rs) {
				i++
				if rs[i] != '\n' && rs[i] != '\r' {
					b.WriteRune(rs[i])
					inTok = true
				}
			}
		case ' ', '\t', '\r':
			flush()
		case '\n', ';', '&', '|', '(', ')', '`':
			end()
		case '#':
			if !inTok {
				for i < len(rs) && rs[i] != '\n' {
					i++
				}
				end()
			} else {
				b.WriteRune(c)
			}
		default:
			b.WriteRune(c)
			inTok = true
		}
	}
	end()
	return segs
}

var envAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

var prefixWords = map[string]bool{
	"sudo": true, "exec": true, "time": true, "nohup": true, "env": true, "command": true,
	"RUN": true, "run:": true, "-": true, "$": true, ">": true, "%": true, "!": true, "-E": true,
	"then": true, "do": true, "else": true, "{": true, "xargs": true, "-n": false,
}

var pythonRe = regexp.MustCompile(`^(python|python3|py)(\.[0-9]+)?(\.exe)?$`)

func parseSegment(t []string) []Hit {
	for len(t) > 0 && (prefixWords[t[0]] || envAssign.MatchString(t[0])) {
		t = t[1:]
	}
	if len(t) >= 3 && pythonRe.MatchString(path.Base(t[0])) && t[1] == "-m" {
		t = t[2:]
	}
	if len(t) < 2 {
		return nil
	}
	cmd := strings.TrimSuffix(path.Base(t[0]), ".exe")
	cmd = strings.TrimSuffix(cmd, ".cmd")
	sub, rest := t[1], t[2:]
	switch {
	case cmd == "npm":
		switch sub {
		case "install", "i", "add", "in", "ins", "inst", "insta", "instal", "isnt", "isnta", "isntal", "isntall":
			return npmArgs(rest, "npm")
		case "exec", "x":
			return execArgs(rest, eco.NPM, "npm exec")
		}
	case cmd == "pnpm":
		switch sub {
		case "add", "install", "i":
			return npmArgs(rest, "pnpm")
		case "dlx":
			return execArgs(rest, eco.NPM, "pnpm dlx")
		}
	case cmd == "yarn":
		switch sub {
		case "add":
			return npmArgs(rest, "yarn")
		case "dlx":
			return execArgs(rest, eco.NPM, "yarn dlx")
		case "global":
			if len(rest) > 0 && rest[0] == "add" {
				return npmArgs(rest[1:], "yarn")
			}
		}
	case cmd == "bun":
		switch sub {
		case "add", "a", "install", "i":
			return npmArgs(rest, "bun")
		case "x":
			return execArgs(rest, eco.NPM, "bunx")
		}
	case cmd == "npx" || cmd == "bunx":
		return execArgs(t[1:], eco.NPM, cmd)
	case strings.HasPrefix(cmd, "pip") && !strings.HasPrefix(cmd, "pipx") && !strings.HasPrefix(cmd, "pipenv"):
		if sub == "install" || sub == "download" {
			return pipArgs(rest, cmd)
		}
	case cmd == "pipenv":
		if sub == "install" {
			return pipArgs(rest, cmd)
		}
	case cmd == "uv":
		switch sub {
		case "add":
			return pipArgs(rest, "uv add")
		case "pip":
			if len(rest) > 0 && rest[0] == "install" {
				return pipArgs(rest[1:], "uv pip")
			}
		case "tool":
			if len(rest) > 0 && rest[0] == "install" {
				return pipArgs(rest[1:], "uv tool")
			}
			if len(rest) > 0 && rest[0] == "run" {
				return pyExec(rest[1:], "uvx")
			}
		}
	case cmd == "uvx":
		return pyExec(t[1:], "uvx")
	case cmd == "pipx":
		switch sub {
		case "install", "inject":
			return pipArgs(rest, "pipx")
		case "run":
			return pyExec(rest, "pipx run")
		}
	case cmd == "poetry" || cmd == "pdm" || cmd == "rye" || cmd == "hatch":
		if sub == "add" {
			return pipArgs(rest, cmd)
		}
	case cmd == "cargo":
		if sub == "add" || sub == "install" || sub == "binstall" {
			return cargoArgs(rest, "cargo "+sub)
		}
	case cmd == "go":
		if sub == "get" || sub == "install" || sub == "run" {
			return goArgs(rest, sub)
		}
	case cmd == "gem":
		if sub == "install" || sub == "i" {
			return gemArgs(rest, "gem")
		}
	case cmd == "bundle" || cmd == "bundler":
		if sub == "add" {
			return gemArgs(rest, "bundle add")
		}
	}
	return nil
}

func set(xs ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// positional walks args, skipping flags and the values of flags in valued.
// It reports abort=true when a flag in abortOn appears (e.g. --git, --path).
func positional(args []string, valued, abortOn map[string]bool) (pos []string, flagVals map[string][]string, abort bool) {
	flagVals = map[string][]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			name, val, hasVal := strings.Cut(a, "=")
			if abortOn[name] {
				return nil, flagVals, true
			}
			if valued[name] {
				if !hasVal && i+1 < len(args) {
					i++
					val = args[i]
				}
				flagVals[name] = append(flagVals[name], val)
			}
			continue
		}
		pos = append(pos, a)
	}
	return pos, flagVals, false
}

var npmValued = set("--registry", "--prefix", "-w", "--workspace", "--tag", "--omit", "--include",
	"--save-prefix", "--filter", "-F", "--dir", "-C", "--cache", "--userconfig", "--loglevel", "--network-concurrency")

func npmArgs(args []string, tool string) []Hit {
	pos, _, _ := positional(args, npmValued, nil)
	var hits []Hit
	for _, p := range pos {
		if n, ok := NPMName(p); ok {
			hits = append(hits, Hit{eco.NPM, n, tool})
		}
	}
	return hits
}

func execArgs(args []string, e eco.Ecosystem, tool string) []Hit {
	var hits []Hit
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-p" || a == "--package":
			if i+1 < len(args) {
				i++
				if n, ok := NPMName(args[i]); ok {
					hits = append(hits, Hit{e, n, tool})
				}
			}
		case strings.HasPrefix(a, "--package="):
			if n, ok := NPMName(strings.TrimPrefix(a, "--package=")); ok {
				hits = append(hits, Hit{e, n, tool})
			}
		case a == "-c" || a == "--call":
			return hits
		case strings.HasPrefix(a, "-"):
			if a == "--registry" || a == "--cache" || a == "--prefix" {
				i++
			}
		default:
			if len(hits) > 0 {
				return hits // the binary name supplied by -p; rest are its args
			}
			if n, ok := NPMName(a); ok {
				hits = append(hits, Hit{e, n, tool})
			}
			return hits
		}
	}
	return hits
}

// NPMName extracts the registry name from an npm install spec.
func NPMName(spec string) (string, bool) {
	spec = strings.TrimPrefix(spec, "npm:")
	if i := strings.Index(spec, "@npm:"); i > 0 {
		spec = spec[i+5:]
	}
	for _, p := range []string{"file:", "link:", "workspace:", "git+", "git:", "github:", "gitlab:", "bitbucket:", "http:", "https:", "portal:", "patch:", "jsr:", ".", "/", "~", "$", "<", "{"} {
		if strings.HasPrefix(spec, p) {
			return "", false
		}
	}
	if strings.HasSuffix(spec, ".tgz") || strings.HasSuffix(spec, ".tar.gz") {
		return "", false
	}
	name := spec
	if strings.HasPrefix(spec, "@") {
		if j := strings.Index(spec[1:], "@"); j >= 0 {
			name = spec[:j+1]
		}
	} else if j := strings.Index(spec, "@"); j >= 0 {
		name = spec[:j]
	}
	if !strings.HasPrefix(name, "@") && strings.Contains(name, "/") {
		return "", false // GitHub shorthand user/repo
	}
	return name, eco.ValidName(eco.NPM, name)
}

var pipValued = set("-r", "--requirement", "-c", "--constraint", "-e", "--editable", "-i", "--index-url",
	"--extra-index-url", "-f", "--find-links", "-t", "--target", "--prefix", "--root", "--src", "--platform",
	"--python-version", "--implementation", "--abi", "--progress-bar", "--trusted-host", "--cache-dir", "--log",
	"--proxy", "--retries", "--timeout", "--global-option", "--config-settings", "-C", "--optional", "--group",
	"-G", "--extra", "-E", "--extras", "--index", "--source", "--python", "-p", "--script", "--branch", "--tag",
	"--rev", "--package", "--spec", "--suffix", "--with", "-w", "--from", "--upgrade-package", "-P", "--only-binary",
	"--no-binary", "--default-index", "--index-strategy", "--resolution", "--prerelease", "--constraints", "--overrides")

var pyNameRe = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)`)

// PyName extracts the distribution name from a PEP 508 requirement string.
func PyName(spec string) (string, bool) {
	spec = strings.TrimSpace(spec)
	if spec == "" || strings.Contains(spec, "://") || strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") ||
		strings.HasPrefix(spec, "~") || strings.HasPrefix(spec, "git+") {
		return "", false
	}
	low := strings.ToLower(spec)
	for _, s := range []string{".whl", ".tar.gz", ".zip", ".tgz", ".egg"} {
		if strings.HasSuffix(low, s) {
			return "", false
		}
	}
	m := pyNameRe.FindString(spec)
	if m == "" {
		return "", false
	}
	rest := strings.TrimSpace(spec[len(m):])
	if strings.HasPrefix(rest, "@") || strings.HasPrefix(rest, "/") || strings.HasPrefix(rest, ":") {
		return "", false // direct URL reference or path
	}
	if rest != "" && !strings.ContainsAny(rest[:1], "[<>=!~;,( ") {
		return "", false
	}
	return m, eco.ValidName(eco.PyPI, m)
}

func pipArgs(args []string, tool string) []Hit {
	pos, vals, _ := positional(args, pipValued, set("--git", "--path", "--editable", "-e"))
	var hits []Hit
	for _, p := range pos {
		if n, ok := PyName(p); ok {
			hits = append(hits, Hit{eco.PyPI, n, tool})
		}
	}
	for _, k := range []string{"--with", "-w", "--spec"} {
		for _, v := range vals[k] {
			for _, part := range strings.Split(v, ",") {
				if n, ok := PyName(part); ok {
					hits = append(hits, Hit{eco.PyPI, n, tool})
				}
			}
		}
	}
	return hits
}

// pyExec handles uvx/pipx run: the first positional is a package (unless
// --from/--spec supplies it) and the rest are the tool's own arguments.
func pyExec(args []string, tool string) []Hit {
	var hits []Hit
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			name, val, has := strings.Cut(a, "=")
			if pipValued[name] {
				if !has && i+1 < len(args) {
					i++
					val = args[i]
				}
				if name == "--from" || name == "--spec" || name == "--with" || name == "-w" {
					for _, part := range strings.Split(val, ",") {
						if n, ok := PyName(part); ok {
							hits = append(hits, Hit{eco.PyPI, n, tool})
						}
					}
				}
			}
			continue
		}
		if len(hits) == 0 {
			if n, ok := PyName(a); ok {
				hits = append(hits, Hit{eco.PyPI, n, tool})
			}
		}
		return hits
	}
	return hits
}

var cargoValued = set("-F", "--features", "--rename", "-p", "--package", "--registry", "--target", "--manifest-path",
	"--branch", "--tag", "--rev", "--version", "--vers", "--root", "--bin", "--example", "-j", "--jobs", "--profile", "--target-dir", "--config", "-Z")

func cargoArgs(args []string, tool string) []Hit {
	pos, _, abort := positional(args, cargoValued, set("--git", "--path", "--index"))
	if abort {
		return nil
	}
	var hits []Hit
	for _, p := range pos {
		n, _, _ := strings.Cut(p, "@")
		if eco.ValidName(eco.Crates, n) {
			hits = append(hits, Hit{eco.Crates, n, tool})
		}
	}
	return hits
}

var goValued = set("-tags", "-o", "-modfile", "-mod", "-C", "-ldflags", "-gcflags", "-exec", "-overlay", "-pgo", "-p")

func goArgs(args []string, sub string) []Hit {
	pos, _, _ := positional(args, goValued, nil)
	var hits []Hit
	for _, p := range pos {
		mod, ver, hasVer := strings.Cut(p, "@")
		if sub == "run" && !hasVer {
			continue
		}
		if ver == "none" || strings.HasSuffix(mod, ".go") {
			continue
		}
		mod = strings.TrimSuffix(mod, "/...")
		if eco.ValidName(eco.Go, mod) {
			hits = append(hits, Hit{eco.Go, mod, "go " + sub})
		}
	}
	return hits
}

var gemValued = set("-v", "--version", "-s", "--source", "-i", "--install-dir", "-n", "--bindir", "--platform",
	"-g", "--group", "-r", "--require", "--branch", "--ref", "--glob")

func gemArgs(args []string, tool string) []Hit {
	pos, _, abort := positional(args, gemValued, set("--git", "--github", "--path"))
	if abort {
		return nil
	}
	var hits []Hit
	for _, p := range pos {
		if strings.HasSuffix(p, ".gem") || strings.Contains(p, "/") {
			continue
		}
		n, _, _ := strings.Cut(p, ":")
		if eco.ValidName(eco.Gems, n) {
			hits = append(hits, Hit{eco.Gems, n, tool})
		}
	}
	return hits
}
