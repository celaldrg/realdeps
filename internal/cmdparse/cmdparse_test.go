package cmdparse

import (
	"reflect"
	"testing"
)

func names(hs []Hit) []string {
	var out []string
	for _, h := range hs {
		out = append(out, string(h.Eco)+":"+h.Name)
	}
	return out
}

func TestParse(t *testing.T) {
	cases := []struct {
		cmd  string
		want []string
	}{
		{"pip install requests flask==3.0 'uvicorn[standard]>=0.30'", []string{"pypi:requests", "pypi:flask", "pypi:uvicorn"}},
		{"python3 -m pip install -U -r requirements.txt huggingface-cli", []string{"pypi:huggingface-cli"}},
		{"sudo -E pip3 install --index-url https://x/simple torch", []string{"pypi:torch"}},
		{"pip install ./local.whl git+https://github.com/a/b -e .", nil},
		{"cd app && npm i -D @types/node left-pad@1.3.0 && npm run build", []string{"npm:@types/node", "npm:left-pad"}},
		{"npm install user/repo file:../x https://x/y.tgz", nil},
		{"npx -y create-next-app@latest my-app --ts", []string{"npm:create-next-app"}},
		{"npx -p @mermaid-js/mermaid-cli mmdc -i a.mmd", []string{"npm:@mermaid-js/mermaid-cli"}},
		{"pnpm add -F web zod; yarn add react-codeshift", []string{"npm:zod", "npm:react-codeshift"}},
		{"bunx shadcn@latest init", []string{"npm:shadcn"}},
		{"uv add 'httpx>=0.27' --dev pytest", []string{"pypi:httpx", "pypi:pytest"}},
		{"uvx --from 'ruff==0.6' ruff check .", []string{"pypi:ruff"}},
		{"uvx black .", []string{"pypi:black"}},
		{"pipx install poetry && poetry add -G dev mypy", []string{"pypi:poetry", "pypi:mypy"}},
		{"cargo add serde@1 tokio -F full", []string{"crates:serde", "crates:tokio"}},
		{"cargo add --git https://github.com/a/b foo", nil},
		{"cargo install ripgrep --locked", []string{"crates:ripgrep"}},
		{"go install golang.org/x/tools/cmd/goimports@latest", []string{"go:golang.org/x/tools/cmd/goimports"}},
		{"go run main.go && go get github.com/spf13/cobra@v1.8.0 ./...", []string{"go:github.com/spf13/cobra"}},
		{"gem install rails -v 7.1 && bundle add pg --group production", []string{"gems:rails", "gems:pg"}},
		{"echo pip install fake # not a command", nil},
		{"RUN pip install --no-cache-dir numpy \\\n    pandas", []string{"pypi:numpy", "pypi:pandas"}},
		{"FOO=1 BAR=2 npm install chalk", []string{"npm:chalk"}},
		{"npm install <package-name> $PKG your-package", nil},
		{"pip install package-name", nil},
		{"- run: pip install pytest-cov", []string{"pypi:pytest-cov"}},
		{"ls -la | grep npm", nil},
		{"pip install requests requests", []string{"pypi:requests"}},
	}
	for _, c := range cases {
		got := names(Parse(c.cmd))
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("Parse(%q)\n got %v\nwant %v", c.cmd, got, c.want)
		}
	}
}

func TestPyName(t *testing.T) {
	for in, want := range map[string]string{
		"requests":                        "requests",
		"Django>=4,<5":                    "Django",
		"zope.interface ; python_version": "zope.interface",
		"pkg @ https://x/y.whl":           "",
		"./dir":                           "",
		"name:with":                       "",
	} {
		got, _ := PyName(in)
		if got != want {
			t.Errorf("PyName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNPMName(t *testing.T) {
	for in, want := range map[string]string{
		"@scope/pkg@^1":    "@scope/pkg",
		"lodash@latest":    "lodash",
		"alias@npm:real@2": "real",
		"npm:@a/b":         "@a/b",
		"workspace:*":      "",
		"github:user/repo": "",
	} {
		got, _ := NPMName(in)
		if got != want {
			t.Errorf("NPMName(%q) = %q, want %q", in, got, want)
		}
	}
}
