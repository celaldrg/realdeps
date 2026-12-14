package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/celaldrg/realdeps/internal/cmdparse"
	"github.com/celaldrg/realdeps/internal/verdict"
)

// commandFromToolCall digs the shell command out of an agent's hook payload.
// Claude Code and Gemini CLI send {"tool_input":{"command":"..."}}; others use
// "command", "cmd" or an argv array.
func commandFromToolCall(raw []byte) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	pick := func(v any) string {
		switch x := v.(type) {
		case string:
			return x
		case []any:
			parts := make([]string, 0, len(x))
			for _, p := range x {
				if s, ok := p.(string); ok {
					parts = append(parts, s)
				}
			}
			return strings.Join(parts, " ")
		}
		return ""
	}
	for _, k := range []string{"tool_input", "toolInput", "input", "params", "arguments"} {
		if sub, ok := m[k].(map[string]any); ok {
			for _, ck := range []string{"command", "cmd", "script"} {
				if s := pick(sub[ck]); s != "" {
					return s
				}
			}
		}
	}
	for _, ck := range []string{"command", "cmd"} {
		if s := pick(m[ck]); s != "" {
			return s
		}
	}
	return ""
}

const hookConfigClaude = `{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [{ "type": "command", "command": "realdeps hook --agent claude" }]
      }
    ]
  }
}
`

const hookConfigGemini = `{
  "hooks": {
    "BeforeTool": [
      {
        "matcher": "run_shell_command",
        "hooks": [{ "type": "command", "command": "realdeps hook --agent gemini" }]
      }
    ]
  }
}
`

func runHook(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "print-config" {
		agent := "claude"
		if len(args) > 1 {
			agent = args[1]
		}
		switch agent {
		case "claude", "claude-code":
			fmt.Fprint(stdout, "// add to .claude/settings.json (project) or ~/.claude/settings.json (user)\n"+hookConfigClaude)
		case "gemini", "gemini-cli":
			fmt.Fprint(stdout, "// add to .gemini/settings.json (project) or ~/.gemini/settings.json (user)\n"+hookConfigGemini)
		default:
			fmt.Fprintln(stderr, "realdeps hook print-config: agent must be claude or gemini")
			return 2
		}
		return 0
	}
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	fs.SetOutput(stderr)
	agent := fs.String("agent", "claude", "")
	var c common
	c.bind(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, 4<<20))
	if err != nil {
		return 0
	}
	command := commandFromToolCall(raw)
	if command == "" {
		command = strings.TrimSpace(string(raw)) // plain command on stdin
		if strings.HasPrefix(command, "{") {
			return 0
		}
	}
	hits := cmdparse.Parse(command)
	if len(hits) == 0 {
		return 0
	}
	ck, _, ok := newChecker(c, stderr)
	if !ok {
		return 0 // never wedge the agent on a config error
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rs := ck.Check(ctx, hitsToDeps(hits))
	if ck.Cache != nil {
		_ = ck.Cache.Save()
	}
	var blocked, warned []string
	for _, r := range rs {
		if r.Level < verdict.Warn {
			continue
		}
		var why []string
		for _, f := range r.Findings {
			if f.Level >= verdict.Warn {
				why = append(why, f.Message)
			}
		}
		line := fmt.Sprintf("- %s package %q: %s", r.Eco, r.Name, strings.Join(why, "; "))
		if r.Suggestion != "" {
			line += fmt.Sprintf(" Did you mean %q?", r.Suggestion)
		}
		if r.Level == verdict.Block {
			blocked = append(blocked, line)
		} else {
			warned = append(warned, line)
		}
	}
	if len(blocked) > 0 {
		if len(warned) > 0 {
			blocked = append(blocked, warned...)
		}
		fmt.Fprintf(stderr, "realdeps blocked this install:\n%s\nVerify the real name (registry page or official docs) before retrying.\nIf it is intended, ask the user to add it to \"allow\" in .realdeps.json.\n",
			strings.Join(blocked, "\n"))
		return 2
	}
	if len(warned) > 0 {
		reason := "realdeps: check before installing:\n" + strings.Join(warned, "\n")
		if *agent == "claude" || *agent == "claude-code" {
			out, _ := json.Marshal(map[string]any{"hookSpecificOutput": map[string]any{
				"hookEventName":            "PreToolUse",
				"permissionDecision":       "ask",
				"permissionDecisionReason": reason,
			}})
			fmt.Fprintln(stdout, string(out))
			return 0
		}
		fmt.Fprintln(stderr, reason)
	}
	return 0
}

const shellInit = `# realdeps shell guard: checks packages before installers fetch them.
# Bypass once with: command <tool> ...
__realdeps_guard() {
  local tool="$1"; shift
  realdeps cmd -q -- "$tool" "$@" || { echo "realdeps: install stopped. Re-run with 'command $tool ...' to override." >&2; return 1; }
  command "$tool" "$@"
}
for __rd in npm npx pnpm yarn bun bunx pip pip3 uv uvx pipx poetry pdm cargo go gem bundle; do
  eval "$__rd() { __realdeps_guard $__rd \"\$@\"; }"
done
unset __rd
`

func runShellInit(args []string, stdout, stderr io.Writer) int {
	sh := "bash"
	if len(args) > 0 {
		sh = args[0]
	}
	if sh != "bash" && sh != "zsh" && sh != "sh" {
		fmt.Fprintln(stderr, "realdeps shell-init: supported shells are bash and zsh")
		return 2
	}
	fmt.Fprint(stdout, shellInit)
	return 0
}
