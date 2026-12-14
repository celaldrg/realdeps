// Package manifest discovers dependency manifests and documentation in a
// project tree and extracts every registry package they reference.
package manifest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/celaldrg/realdeps/internal/cmdparse"
	"github.com/celaldrg/realdeps/internal/eco"
)

// Kind classifies a discovered file.
type Kind int

const (
	KindNone Kind = iota
	KindPackageJSON
	KindRequirements
	KindPyproject
	KindCargo
	KindGoMod
	KindGemfile
	KindGemspec
	KindMarkdown
	KindScript // shell, Dockerfile, CI yaml, Makefile: every line is a command
)

var reqRe = regexp.MustCompile(`(?i)^(.*requirements.*|constraints.*)\.(txt|in)$`)

// Classify decides how a file should be read, based on its name.
func Classify(name string, docs bool) Kind {
	base := filepath.Base(name)
	low := strings.ToLower(base)
	switch {
	case base == "package.json":
		return KindPackageJSON
	case reqRe.MatchString(base):
		return KindRequirements
	case base == "pyproject.toml":
		return KindPyproject
	case base == "Cargo.toml":
		return KindCargo
	case base == "go.mod":
		return KindGoMod
	case base == "Gemfile" || base == "gems.rb":
		return KindGemfile
	case strings.HasSuffix(base, ".gemspec"):
		return KindGemspec
	}
	if !docs {
		return KindNone
	}
	switch {
	case strings.HasSuffix(low, ".md"), strings.HasSuffix(low, ".mdx"), strings.HasSuffix(low, ".markdown"), strings.HasSuffix(low, ".mdc"):
		return KindMarkdown
	case strings.Contains(low, "lock"):
		return KindNone
	case strings.HasSuffix(low, ".sh"), strings.HasSuffix(low, ".bash"), strings.HasSuffix(low, ".zsh"),
		strings.HasPrefix(base, "Dockerfile"), strings.HasSuffix(low, ".dockerfile"), strings.HasPrefix(low, "containerfile"),
		base == "Makefile", base == "justfile", base == "Justfile", strings.HasSuffix(low, ".yml"), strings.HasSuffix(low, ".yaml"),
		base == "Procfile", strings.HasSuffix(low, ".ps1"):
		return KindScript
	}
	return KindNone
}

var skipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "target": true, ".venv": true, "venv": true, "env": true,
	".tox": true, "dist": true, "build": true, "__pycache__": true, "site-packages": true, ".git": true,
	".hg": true, ".svn": true, ".next": true, ".nuxt": true, ".cache": true, ".mypy_cache": true,
	".pytest_cache": true, "bower_components": true, ".terraform": true, "testdata": true, "fixtures": true,
}

// File is one file that contributed dependencies.
type File struct {
	Path string
	Kind Kind
	Deps int
}

// Walk discovers files under roots and returns every dependency they reference.
func Walk(roots []string, docs bool) ([]eco.Dep, []File, error) {
	var deps []eco.Dep
	var files []File
	visit := func(p string) {
		k := Classify(p, docs)
		if k == KindNone {
			return
		}
		st, err := os.Stat(p)
		if err != nil || st.Size() > 2<<20 {
			return
		}
		data, err := os.ReadFile(p)
		if err != nil || bytes.IndexByte(data, 0) >= 0 {
			return
		}
		ds := Parse(p, k, data)
		if len(ds) > 0 || k < KindMarkdown {
			files = append(files, File{p, k, len(ds)})
		}
		deps = append(deps, ds...)
	}
	for _, root := range roots {
		st, err := os.Stat(root)
		if err != nil {
			return nil, nil, err
		}
		if !st.IsDir() {
			k := Classify(root, true)
			if k == KindNone {
				k = KindScript
			}
			data, err := os.ReadFile(root)
			if err != nil {
				return nil, nil, err
			}
			ds := Parse(root, k, data)
			files = append(files, File{root, k, len(ds)})
			deps = append(deps, ds...)
			continue
		}
		err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				n := d.Name()
				if p != root && (skipDirs[n] || (strings.HasPrefix(n, ".") && n != ".github" && n != ".claude" && n != ".cursor" && n != ".gemini" && n != ".codex" && n != ".agents")) {
					return filepath.SkipDir
				}
				return nil
			}
			if d.Type().IsRegular() {
				visit(p)
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].Kind < files[j].Kind })
	return deps, files, nil
}

// Parse extracts dependencies from one file's contents.
func Parse(path string, k Kind, data []byte) []eco.Dep {
	switch k {
	case KindPackageJSON:
		return parsePackageJSON(path, data)
	case KindRequirements:
		return parseRequirements(path, data)
	case KindPyproject:
		return parsePyproject(path, data)
	case KindCargo:
		return parseCargo(path, data)
	case KindGoMod:
		return parseGoMod(path, data)
	case KindGemfile, KindGemspec:
		return parseGemfile(path, data)
	case KindMarkdown:
		return fromCommands(path, MarkdownCommands(string(data)))
	case KindScript:
		low := strings.ToLower(path)
		if strings.HasSuffix(low, ".yml") || strings.HasSuffix(low, ".yaml") {
			return fromCommands(path, YAMLCommands(string(data)))
		}
		return fromCommands(path, ScriptCommands(string(data)))
	}
	return nil
}

func dep(e eco.Ecosystem, name, file string, line int, via string) eco.Dep {
	return eco.Dep{Eco: e, Name: name, Location: eco.Location{File: file, Line: line, Via: via}}
}

func lineOf(text string, idx int) int {
	if idx < 0 {
		return 0
	}
	return strings.Count(text[:idx], "\n") + 1
}

func parsePackageJSON(path string, data []byte) []eco.Dep {
	var pj map[string]json.RawMessage
	if json.Unmarshal(data, &pj) != nil {
		return nil
	}
	text := string(data)
	var out []eco.Dep
	for _, sec := range []string{"dependencies", "devDependencies", "optionalDependencies", "peerDependencies"} {
		raw, ok := pj[sec]
		if !ok {
			continue
		}
		var m map[string]string
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		secIdx := strings.Index(text, "\""+sec+"\"")
		names := make([]string, 0, len(m))
		for n := range m {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			spec := strings.TrimSpace(m[n])
			name := n
			if strings.HasPrefix(spec, "npm:") {
				real, ok := cmdparse.NPMName(spec)
				if !ok {
					continue
				}
				name = real
			} else if !registrySpec(spec) {
				continue
			}
			if !eco.ValidName(eco.NPM, name) {
				continue
			}
			idx := -1
			if secIdx >= 0 {
				if j := strings.Index(text[secIdx:], "\""+n+"\""); j >= 0 {
					idx = secIdx + j
				}
			}
			out = append(out, dep(eco.NPM, name, path, lineOf(text, idx), "manifest"))
		}
	}
	return out
}

func parseRequirements(path string, data []byte) []eco.Dep {
	var out []eco.Dep
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	ln := 0
	for sc.Scan() {
		ln++
		t := strings.TrimSpace(sc.Text())
		if i := strings.Index(t, " #"); i >= 0 {
			t = strings.TrimSpace(t[:i])
		}
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "-") {
			continue
		}
		if n, ok := cmdparse.PyName(t); ok {
			out = append(out, dep(eco.PyPI, n, path, ln, "manifest"))
		}
	}
	return out
}

// tomlScan walks a TOML file line by line, reporting the current table,
// key/value pairs and the strings of multi-line arrays. It is deliberately
// small: manifests only need tables, keys, strings and arrays.
type tomlItem struct {
	table string
	key   string
	value string // raw value text (first line for arrays)
	strs  []string
	line  int
}

func stripComment(s string) string {
	var q byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if q != 0 {
			if c == '\\' && q == '"' {
				i++
			} else if c == q {
				q = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			q = c
		} else if c == '#' {
			return s[:i]
		}
	}
	return s
}

var strRe = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"|'([^']*)'`)
var inlineTableRe = regexp.MustCompile(`\{[^}]*\}`)

func quotedStrings(s string) []string {
	s = inlineTableRe.ReplaceAllString(s, "")
	var out []string
	for _, m := range strRe.FindAllStringSubmatch(s, -1) {
		if m[1] != "" {
			out = append(out, m[1])
		} else {
			out = append(out, m[2])
		}
	}
	return out
}

func unquoteKey(k string) string {
	k = strings.TrimSpace(k)
	if len(k) >= 2 && (k[0] == '"' || k[0] == '\'') && k[len(k)-1] == k[0] {
		return k[1 : len(k)-1]
	}
	return k
}

func bracketDepth(s string) int {
	s = strRe.ReplaceAllString(s, "")
	return strings.Count(s, "[") - strings.Count(s, "]")
}

func tomlScan(data []byte) []tomlItem {
	var items []tomlItem
	table := ""
	lines := strings.Split(string(data), "\n")
	for i := 0; i < len(lines); i++ {
		t := strings.TrimSpace(stripComment(lines[i]))
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "[") {
			h := strings.Trim(t, "[] ")
			table = h
			items = append(items, tomlItem{table: table, line: i + 1})
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		it := tomlItem{table: table, key: unquoteKey(k), value: v, line: i + 1}
		if strings.HasPrefix(v, "[") {
			depth := bracketDepth(v)
			it.strs = append(it.strs, quotedStrings(v)...)
			for depth > 0 && i+1 < len(lines) {
				i++
				l := strings.TrimSpace(stripComment(lines[i]))
				depth += bracketDepth(l)
				it.strs = append(it.strs, quotedStrings(l)...)
			}
		} else if strings.HasPrefix(v, "{") {
			for strings.Count(it.value, "{") > strings.Count(it.value, "}") && i+1 < len(lines) {
				i++
				it.value += " " + strings.TrimSpace(stripComment(lines[i]))
			}
		}
		items = append(items, it)
	}
	return items
}

var poetryDepTable = regexp.MustCompile(`^tool\.poetry\.(dependencies|dev-dependencies|group\.[^.]+\.dependencies)$`)

func parsePyproject(path string, data []byte) []eco.Dep {
	var out []eco.Dep
	add := func(spec string, line int) {
		if n, ok := cmdparse.PyName(spec); ok {
			out = append(out, dep(eco.PyPI, n, path, line, "manifest"))
		}
	}
	for _, it := range tomlScan(data) {
		switch {
		case it.key == "":
		case it.table == "project" && it.key == "dependencies",
			it.table == "project.optional-dependencies",
			it.table == "dependency-groups",
			it.table == "build-system" && it.key == "requires",
			it.table == "tool.uv" && (it.key == "dev-dependencies" || it.key == "constraint-dependencies"):
			for _, s := range it.strs {
				add(s, it.line)
			}
		case poetryDepTable.MatchString(it.table):
			if strings.EqualFold(it.key, "python") || strings.Contains(it.value, "path") && strings.Contains(it.value, "=") && strings.HasPrefix(it.value, "{") && (strings.Contains(it.value, "path =") || strings.Contains(it.value, "path=")) {
				continue
			}
			if strings.HasPrefix(it.value, "{") && (strings.Contains(it.value, "git") || strings.Contains(it.value, "url")) {
				continue
			}
			add(it.key, it.line)
		}
	}
	return out
}

var cargoTable = regexp.MustCompile(`(^|\.)(dev-|build-)?dependencies$`)
var cargoSubTable = regexp.MustCompile(`(^|\.)(dev-|build-)?dependencies\.([A-Za-z0-9_-]+)$`)
var pkgKeyRe = regexp.MustCompile(`package\s*=\s*"([^"]+)"`)
var localKeyRe = regexp.MustCompile(`(^|[{,\s])(path|git|workspace)\s*=`)

func parseCargo(path string, data []byte) []eco.Dep {
	var out []eco.Dep
	type pending struct {
		name string
		line int
		skip bool
	}
	var cur *pending
	flush := func() {
		if cur != nil && !cur.skip && eco.ValidName(eco.Crates, cur.name) {
			out = append(out, dep(eco.Crates, cur.name, path, cur.line, "manifest"))
		}
		cur = nil
	}
	for _, it := range tomlScan(data) {
		if it.key == "" { // table header
			flush()
			if m := cargoSubTable.FindStringSubmatch(it.table); m != nil {
				cur = &pending{name: m[3], line: it.line}
			}
			continue
		}
		if cur != nil && cargoSubTable.MatchString(it.table) {
			switch it.key {
			case "path", "git", "workspace":
				cur.skip = true
			case "package":
				if s := quotedStrings(it.value); len(s) > 0 {
					cur.name = s[0]
				}
			}
			continue
		}
		if !cargoTable.MatchString(it.table) {
			continue
		}
		name := it.key
		if strings.HasPrefix(it.value, "{") {
			if localKeyRe.MatchString(it.value) {
				continue
			}
			if m := pkgKeyRe.FindStringSubmatch(it.value); m != nil {
				name = m[1]
			}
		}
		if eco.ValidName(eco.Crates, name) {
			out = append(out, dep(eco.Crates, name, path, it.line, "manifest"))
		}
	}
	flush()
	return out
}

func parseGoMod(path string, data []byte) []eco.Dep {
	lines := strings.Split(string(data), "\n")
	local := map[string]bool{}
	for _, l := range lines {
		t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "replace"))
		if from, to, ok := strings.Cut(t, "=>"); ok {
			to = strings.TrimSpace(to)
			if strings.HasPrefix(to, ".") || strings.HasPrefix(to, "/") {
				local[strings.Fields(from)[0]] = true
			}
		}
	}
	var out []eco.Dep
	inReq := false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if c := strings.Index(t, "//"); c >= 0 {
			t = strings.TrimSpace(t[:c])
		}
		switch {
		case t == "require (":
			inReq = true
			continue
		case inReq && t == ")":
			inReq = false
			continue
		case strings.HasPrefix(t, "require "):
			t = strings.TrimSpace(strings.TrimPrefix(t, "require "))
		case !inReq:
			continue
		}
		fs := strings.Fields(t)
		if len(fs) < 2 || local[fs[0]] || !eco.ValidName(eco.Go, fs[0]) {
			continue
		}
		out = append(out, dep(eco.Go, fs[0], path, i+1, "manifest"))
	}
	return out
}

var gemLineRe = regexp.MustCompile(`^\s*gem\s*\(?\s*["']([^"']+)["'](.*)$`)
var gemspecRe = regexp.MustCompile(`\.add_(?:runtime_|development_)?dependency\s*\(?\s*["']([^"']+)["']`)

func parseGemfile(path string, data []byte) []eco.Dep {
	var out []eco.Dep
	for i, l := range strings.Split(string(data), "\n") {
		if m := gemLineRe.FindStringSubmatch(l); m != nil {
			rest := m[2]
			if strings.Contains(rest, "path:") || strings.Contains(rest, "git:") || strings.Contains(rest, "github:") ||
				strings.Contains(rest, ":path") || strings.Contains(rest, ":git") {
				continue
			}
			if eco.ValidName(eco.Gems, m[1]) {
				out = append(out, dep(eco.Gems, m[1], path, i+1, "manifest"))
			}
			continue
		}
		if m := gemspecRe.FindStringSubmatch(l); m != nil && eco.ValidName(eco.Gems, m[1]) {
			out = append(out, dep(eco.Gems, m[1], path, i+1, "manifest"))
		}
	}
	return out
}

// Cmd is a command line found in a document, with its 1-based line number.
type Cmd struct {
	Line int
	Text string
}

var shellLangs = map[string]bool{"": true, "bash": true, "sh": true, "shell": true, "zsh": true, "console": true,
	"terminal": true, "shell-session": true, "shellsession": true, "powershell": true, "ps1": true, "pwsh": true, "cmd": true,
	"bat": true, "fish": true, "dockerfile": true, "docker": true, "yaml": true, "yml": true, "text": true, "txt": true, "makefile": true}

var inlineCodeRe = regexp.MustCompile("`([^`\n]+)`")

// MarkdownCommands returns shell commands from fenced blocks and inline code.
func MarkdownCommands(text string) []Cmd {
	var out []Cmd
	lines := strings.Split(text, "\n")
	inFence, take := false, false
	fence := ""
	var buf strings.Builder
	start := 0
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			mark := t[:3]
			if !inFence {
				inFence, fence = true, mark
				lang := strings.ToLower(strings.TrimSpace(strings.Trim(t, "`~")))
				lang, _, _ = strings.Cut(lang, " ")
				lang = strings.Trim(lang, "{}.")
				take = shellLangs[lang]
				continue
			}
			if mark == fence {
				inFence = false
				continue
			}
		}
		if inFence {
			if !take {
				continue
			}
			if buf.Len() == 0 {
				start = i + 1
			}
			if strings.HasSuffix(t, "\\") || strings.HasSuffix(t, "^") || strings.HasSuffix(t, "`") && strings.Count(t, "`")%2 == 1 {
				buf.WriteString(strings.TrimRight(t, "\\^`") + " ")
				continue
			}
			buf.WriteString(t)
			out = append(out, Cmd{start, buf.String()})
			buf.Reset()
			continue
		}
		for _, m := range inlineCodeRe.FindAllStringSubmatch(l, -1) {
			out = append(out, Cmd{i + 1, m[1]})
		}
	}
	return out
}

// ScriptCommands treats every line as a command, joining continuations.
func ScriptCommands(text string) []Cmd {
	var out []Cmd
	var buf strings.Builder
	start := 0
	for i, l := range strings.Split(text, "\n") {
		t := strings.TrimSpace(l)
		if buf.Len() == 0 {
			start = i + 1
		}
		if strings.HasSuffix(t, "\\") {
			buf.WriteString(strings.TrimSuffix(t, "\\") + " ")
			continue
		}
		buf.WriteString(t)
		if s := buf.String(); strings.TrimSpace(s) != "" {
			out = append(out, Cmd{start, s})
		}
		buf.Reset()
	}
	return out
}

func fromCommands(path string, cmds []Cmd) []eco.Dep {
	var out []eco.Dep
	for _, c := range cmds {
		for _, h := range cmdparse.Parse(c.Text) {
			out = append(out, dep(h.Eco, h.Name, path, c.Line, "command"))
		}
	}
	return out
}

// registrySpec reports whether a package.json version spec resolves from the
// npm registry (as opposed to a file, link, workspace, git or URL source).
func registrySpec(spec string) bool {
	for _, p := range []string{"file:", "link:", "workspace:", "git", "github:", "gitlab:", "bitbucket:", "http:", "https:", "portal:", "patch:", "jsr:", "./", "../", "/", "~/"} {
		if strings.HasPrefix(spec, p) {
			return false
		}
	}
	return !strings.Contains(spec, "/")
}

var yamlCmdKey = regexp.MustCompile(`^(\s*)(?:-\s+)?(run|script|before_script|after_script|install|command|cmd|commands|entrypoint|setup)\s*:\s*(.*)$`)

// YAMLCommands returns only the shell commands of CI/compose YAML: run:
// values and blocks, and script: lists. Prose fields are ignored.
func YAMLCommands(text string) []Cmd {
	var out []Cmd
	lines := strings.Split(text, "\n")
	blockIndent := -1
	for i, l := range lines {
		indent := len(l) - len(strings.TrimLeft(l, " "))
		t := strings.TrimSpace(l)
		if blockIndent >= 0 {
			if t == "" {
				continue
			}
			if indent > blockIndent {
				t = strings.TrimPrefix(t, "- ")
				out = append(out, Cmd{i + 1, strings.Trim(t, "\"'")})
				continue
			}
			blockIndent = -1
		}
		m := yamlCmdKey.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		rest := strings.TrimSpace(m[3])
		if rest == "" || strings.HasPrefix(rest, "|") || strings.HasPrefix(rest, ">") {
			blockIndent = len(m[1])
			continue
		}
		if strings.HasPrefix(rest, "[") { // flow sequence: [a, b]
			rest = strings.Trim(rest, "[]")
			rest = strings.ReplaceAll(rest, "\", \"", " ")
			rest = strings.ReplaceAll(rest, "', '", " ")
		}
		out = append(out, Cmd{i + 1, strings.Trim(rest, "\"'")})
	}
	return out
}
