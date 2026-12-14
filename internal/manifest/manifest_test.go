package manifest

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/celaldrg/realdeps/internal/eco"
)

func keys(ds []eco.Dep) []string {
	var out []string
	for _, d := range ds {
		out = append(out, string(d.Eco)+":"+d.Name)
	}
	return out
}

func TestPackageJSON(t *testing.T) {
	src := `{
  "name": "app",
  "dependencies": {
    "react": "^18.2.0",
    "local": "file:../local",
    "gh": "user/repo",
    "aliased": "npm:real-pkg@^2",
    "ws": "workspace:*"
  },
  "devDependencies": { "@types/node": "20.x", "vitest": "*" }
}`
	ds := Parse("package.json", KindPackageJSON, []byte(src))
	want := []string{"npm:real-pkg", "npm:react", "npm:@types/node", "npm:vitest"}
	if got := keys(ds); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if ds[1].Line != 4 {
		t.Errorf("react line = %d, want 4", ds[1].Line)
	}
}

func TestRequirements(t *testing.T) {
	src := "# comment\nrequests==2.31\n-r other.txt\nnumpy>=1.26 # math\n--index-url https://x\ngit+https://github.com/a/b\nuvicorn[standard]\n"
	got := keys(Parse("requirements.txt", KindRequirements, []byte(src)))
	want := []string{"pypi:requests", "pypi:numpy", "pypi:uvicorn"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestPyproject(t *testing.T) {
	src := `[build-system]
requires = ["hatchling"]

[project]
name = "x"
dependencies = [
  "httpx>=0.27",  # http
  "pydantic[email]>=2",
]

[project.optional-dependencies]
dev = ["pytest", "ruff"]

[dependency-groups]
lint = ["mypy", {include-group = "dev"}]

[tool.poetry.dependencies]
python = "^3.11"
fastapi = "^0.110"
mylib = { path = "../mylib" }
other = { git = "https://github.com/a/b" }

[tool.poetry.group.test.dependencies]
hypothesis = "*"
`
	got := keys(Parse("pyproject.toml", KindPyproject, []byte(src)))
	want := []string{"pypi:hatchling", "pypi:httpx", "pypi:pydantic", "pypi:pytest", "pypi:ruff", "pypi:mypy", "pypi:fastapi", "pypi:hypothesis"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestCargo(t *testing.T) {
	src := `[package]
name = "x"

[dependencies]
serde = { version = "1", features = ["derive"] }
tokio = "1"
local = { path = "../local" }
shared = { workspace = true }
renamed = { package = "real-crate", version = "0.3" }

[target.'cfg(windows)'.dependencies]
winapi = "0.3"

[dev-dependencies.criterion]
version = "0.5"

[build-dependencies.gitdep]
git = "https://github.com/a/b"
`
	got := keys(Parse("Cargo.toml", KindCargo, []byte(src)))
	want := []string{"crates:serde", "crates:tokio", "crates:real-crate", "crates:winapi", "crates:criterion"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestGoMod(t *testing.T) {
	src := `module example.com/app

go 1.22

require github.com/spf13/cobra v1.8.0

require (
	golang.org/x/sync v0.7.0 // indirect
	example.com/local v0.0.0
)

replace example.com/local => ../local
`
	got := keys(Parse("go.mod", KindGoMod, []byte(src)))
	want := []string{"go:github.com/spf13/cobra", "go:golang.org/x/sync"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestGemfile(t *testing.T) {
	src := "source 'https://rubygems.org'\ngem 'rails', '~> 7.1'\ngem \"pg\"\ngem 'mine', path: '../mine'\ngem 'edge', github: 'a/b'\n"
	got := keys(Parse("Gemfile", KindGemfile, []byte(src)))
	if want := []string{"gems:rails", "gems:pg"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestMarkdown(t *testing.T) {
	src := "# Tool\n\nInstall with `pip install fastmcp-tools`.\n\n```bash\n$ npm install -g \\\n  mcp-helper-cli\n```\n\n```python\nimport os  # pip install notreal\n```\n\n```console\nuvx skill-runner\n```\n"
	ds := Parse("SKILL.md", KindMarkdown, []byte(src))
	got := keys(ds)
	want := []string{"pypi:fastmcp-tools", "npm:mcp-helper-cli", "pypi:skill-runner"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if ds[1].Line != 6 || ds[0].Line != 3 {
		t.Errorf("lines = %d,%d", ds[0].Line, ds[1].Line)
	}
}

func TestWalk(t *testing.T) {
	dir := t.TempDir()
	write := func(p, s string) {
		full := filepath.Join(dir, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		os.WriteFile(full, []byte(s), 0o644)
	}
	write("requirements.txt", "requests\n")
	write("node_modules/x/package.json", `{"dependencies":{"ignored":"1"}}`)
	write(".github/workflows/ci.yml", "steps:\n  - run: pip install pytest\n")
	write("docs/guide.md", "Run `cargo add serde`\n")
	write(".hidden/README.md", "`pip install nope`")
	ds, files, err := Walk([]string{dir}, true)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(keys(ds), ",")
	for _, w := range []string{"pypi:requests", "pypi:pytest", "crates:serde"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %s in %s", w, got)
		}
	}
	if strings.Contains(got, "ignored") || strings.Contains(got, "nope") {
		t.Errorf("walked into skipped dir: %s", got)
	}
	if len(files) != 3 {
		t.Errorf("files = %d", len(files))
	}
	ds, _, _ = Walk([]string{dir}, false)
	if len(ds) != 1 {
		t.Errorf("--no-docs should only read manifests, got %v", keys(ds))
	}
}

func TestYAMLCommands(t *testing.T) {
	src := `name: ci
description: "pip install foo or bar to reproduce"
jobs:
  test:
    steps:
      - run: pip install pytest
      - name: deps
        run: |
          npm ci
          npm install -g tsx
      - uses: actions/setup-go@v5
lint:
  script:
    - cargo install cargo-deny
`
	got := keys(Parse("ci.yml", KindScript, []byte(src)))
	want := []string{"pypi:pytest", "npm:tsx", "crates:cargo-deny"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}
