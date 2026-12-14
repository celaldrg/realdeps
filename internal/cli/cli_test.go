package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/celaldrg/realdeps/internal/testreg"
)

func run(t *testing.T, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Run(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func project(t *testing.T) string {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "requirements.txt"), []byte("requests\nfastapi-helpers-pro\nhuggingface-cli\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"dependencies":{"react":"^18","chalk-fork":"^2"}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("Setup:\n\n```bash\nnpx fresh-agent-tool init\n```\n"), 0o644)
	return dir
}

func TestScanText(t *testing.T) {
	testreg.Start(t)
	t.Chdir(t.TempDir())
	code, out, _ := run(t, "", "scan", project(t))
	if code != 1 {
		t.Fatalf("exit %d, want 1\n%s", code, out)
	}
	for _, want := range []string{"huggingface-cli", "does not exist on PyPI", "fresh-agent-tool", "SKILL.md:4", "fastapi-helpers-pro", "3 blocked"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "chalk-fork") {
		t.Errorf("healthy package shown without -v:\n%s", out)
	}
}

func TestScanJSONAndAllow(t *testing.T) {
	testreg.Start(t)
	dir := project(t)
	t.Chdir(dir)
	os.WriteFile(".realdeps.json", []byte(`{"allow":["pypi:huggingface-cli","npm:fresh-*"]}`), 0o644)
	code, out, errs := run(t, "", "scan", ".", "--format", "json")
	var doc struct {
		Summary struct{ Total, Blocked int }
		Results []struct {
			Name, Level string
			Allowed     bool
		}
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("bad json: %v\n%s%s", err, out, errs)
	}
	if doc.Summary.Total != 6 || doc.Summary.Blocked != 1 || code != 1 {
		t.Fatalf("summary %+v code %d\n%s", doc.Summary, code, out)
	}
	code, _, _ = run(t, "", "scan", ".", "--fail-on", "never")
	if code != 0 {
		t.Fatalf("--fail-on never exit %d", code)
	}
}

func TestSARIF(t *testing.T) {
	testreg.Start(t)
	t.Chdir(t.TempDir())
	_, out, _ := run(t, "", "scan", project(t), "--format", "sarif")
	if !strings.Contains(out, "\"realdeps/not-found\"") || !strings.Contains(out, "\"startLine\": 3") {
		t.Fatalf("sarif:\n%s", out)
	}
}

func TestCmdAndCheck(t *testing.T) {
	testreg.Start(t)
	t.Chdir(t.TempDir())
	if code, out, _ := run(t, "", "cmd", "pip", "install", "huggingface-cli"); code != 1 || !strings.Contains(out, "BLOCK") {
		t.Fatalf("cmd: %d %s", code, out)
	}
	if code, out, _ := run(t, "", "cmd", "-c", "ls -la && echo hi"); code != 0 || !strings.Contains(out, "no registry packages") {
		t.Fatalf("cmd none: %d %s", code, out)
	}
	if code, out, _ := run(t, "", "check", "npm:chalk-fork", "gems:solid-gem"); code != 0 || !strings.Contains(out, "chalk-fork") {
		t.Fatalf("check: %d %s", code, out)
	}
	if code, _, errs := run(t, "", "check", "chalk"); code != 2 || !strings.Contains(errs, "needs an ecosystem") {
		t.Fatalf("check no eco: %d %s", code, errs)
	}
}

func TestOffline(t *testing.T) {
	srv := testreg.Start(t)
	t.Chdir(t.TempDir())
	code, out, _ := run(t, "", "check", "pypi:requests", "npm:react", "--offline")
	if code != 0 || srv.Hits() != 0 || !strings.Contains(out, "top 8 package") {
		t.Fatalf("offline: code %d hits %d\n%s", code, srv.Hits(), out)
	}
	run(t, "", "check", "pypi:old-solid-lib")
	hits := srv.Hits()
	run(t, "", "check", "pypi:old-solid-lib")
	if srv.Hits() != hits {
		t.Fatalf("second lookup should come from cache")
	}
}

func TestHookClaude(t *testing.T) {
	testreg.Start(t)
	t.Chdir(t.TempDir())
	payload := `{"session_id":"s","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"cd app && pip install huggingface-cli"}}`
	code, _, errs := run(t, payload, "hook", "--agent", "claude")
	if code != 2 || !strings.Contains(errs, "huggingface-cli") || !strings.Contains(errs, "blocked") {
		t.Fatalf("hook block: %d %s", code, errs)
	}
	// warn -> ask the user, not block
	payload = `{"tool_name":"Bash","tool_input":{"command":"cargo add tiny-crate"}}`
	code, out, _ := run(t, payload, "hook")
	if code != 0 || !strings.Contains(out, "\"permissionDecision\":\"ask\"") {
		t.Fatalf("hook warn: %d %s", code, out)
	}
	// unrelated commands pass silently without network
	code, out, errs = run(t, `{"tool_input":{"command":"git status"}}`, "hook")
	if code != 0 || out != "" || errs != "" {
		t.Fatalf("hook noop: %d %q %q", code, out, errs)
	}
}

func TestHookGeminiAndConfig(t *testing.T) {
	testreg.Start(t)
	t.Chdir(t.TempDir())
	payload := `{"tool_name":"run_shell_command","tool_input":{"command":"npx fresh-agent-tool"}}`
	if code, _, errs := run(t, payload, "hook", "--agent", "gemini"); code != 2 || !strings.Contains(errs, "fresh-agent-tool") {
		t.Fatalf("gemini: %d %s", code, errs)
	}
	if code, out, _ := run(t, "", "hook", "print-config", "claude"); code != 0 || !strings.Contains(out, "PreToolUse") {
		t.Fatalf("print-config: %s", out)
	}
	if code, out, _ := run(t, "", "shell-init", "bash"); code != 0 || !strings.Contains(out, "__realdeps_guard") {
		t.Fatalf("shell-init: %s", out)
	}
}

func TestCommandFromToolCall(t *testing.T) {
	for in, want := range map[string]string{
		`{"tool_input":{"command":"npm i x"}}`:       "npm i x",
		`{"command":["bash","-lc","pip install y"]}`: "bash -lc pip install y",
		`{"params":{"cmd":"cargo add z"}}`:           "cargo add z",
		`{"tool_input":{"file_path":"/tmp/a"}}`:      "",
	} {
		if got := commandFromToolCall([]byte(in)); got != want {
			t.Errorf("%s -> %q want %q", in, got, want)
		}
	}
}
