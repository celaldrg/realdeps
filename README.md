<p align="center">
  <img src="assets/banner.webp" alt="realdeps: stop AI-hallucinated and slopsquatted packages before they install" width="100%">
</p>

<p align="center"><b>Your AI assistant just told you to <code>pip install</code> a package that does not exist. Someone can register it tonight.</b><br>
realdeps checks every package in your manifests, READMEs, agent skills and CI scripts, and every install command your coding agent tries to run, against the real registries. Hallucinated, typosquatted, brand-new and taken-down names are blocked before anything is downloaded. npm, PyPI, crates.io, Go and RubyGems. One static binary, no account.</p>

<p align="center">
  <a href="https://github.com/celaldrg/realdeps/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/celaldrg/realdeps/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/celaldrg/realdeps/releases"><img alt="Release" src="https://img.shields.io/github/v/release/celaldrg/realdeps?sort=semver"></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-blue.svg"></a>
  <img alt="Go 1.24+" src="https://img.shields.io/badge/go-1.24%2B-00ADD8">
  <img alt="Zero dependencies" src="https://img.shields.io/badge/dependencies-0-brightgreen">
</p>

<p align="center">
  <img src="assets/demo.gif" alt="realdeps scanning a demo project: three blocked packages (a hallucinated PyPI name, a typo of python-dateutil, an npm security placeholder) and two warnings, then the Claude Code hook refusing pip install huggingface-cli" width="900">
</p>

## The problem

Code models invent package names. They sound right (`huggingface-cli`, `react-codeshift`, `python-dateutils`), they get pasted into `requirements.txt`, READMEs and agent skill files, and the coding agent runs the install. If the name is free, the install fails and nothing happens. If an attacker has registered it first, their code runs on your laptop or in CI with your tokens. The attack has a name now: **slopsquatting**.

Package managers can't help, because from their point of view nothing is wrong: the name exists (it was just registered) or the name is simply absent. realdeps asks the questions a careful human would ask before installing:

1. **Does it exist?** Not on the registry means the name was made up. `BLOCK`.
2. **Is it what you meant?** One or two edits away from one of the 19,000 most downloaded npm, PyPI and crates.io packages (`reqeusts`, `lodahs`, `es-lint`), or a famous command-name trap (`npx tsc`, `pip install sklearn`, `cv2`, `yaml`). realdeps says which package you probably meant.
3. **Is it trustworthy yet?** First published this week with a handful of downloads, an install script on an obscure package, every release yanked, or an npm security placeholder left behind after a malware takedown.

It reads the places where hallucinated names actually live: manifests **and** the install commands inside Markdown, `SKILL.md` files, Cursor rules, shell scripts, Dockerfiles and CI YAML. And it sits in front of your agent as a pre-tool hook, so a bad `npm install` is refused and the agent is told why.

## Why

Package hallucination is measured, repeatable, and already exploited in the wild:

- **One in five suggested packages did not exist.** The USENIX Security 2025 paper *We Have a Package for You!* (Distinguished Paper Award) generated 576,000 code samples with 16 models; 19.7% of the packages they referenced were hallucinated, 205,474 unique names, and 43% of the fake names came back in all 10 reruns of the same prompt, so an attacker can predict them ([USENIX](https://www.usenix.org/conference/usenixsecurity25/presentation/spracklen), [code and data](https://github.com/Spracks/PackageHallucination)).
- **A fake name got 30,000 real downloads.** Lasso Security noticed models kept recommending `huggingface-cli`, uploaded an empty package under that name and counted more than 30,000 authentic downloads in three months; install instructions for it had made it into a large company's research repository README ([Lasso Security](https://www.lasso.security/blog/ai-package-hallucinations), [The Register](https://www.theregister.com/2024/03/28/ai_bots_hallucinate_software_packages/)).
- **Agent skill files spread hallucinations.** In January 2026 an Aikido researcher claimed `react-codeshift` on npm, a name no one had ever published, and found 237 GitHub repositories already instructing AI agents to run it, mostly through copy-pasted agent skills; downloads started arriving immediately ([Aikido](https://www.aikido.dev/blog/agent-skills-spreading-hallucinated-npx-commands)).
- **Developers keep building one-off checkers.** r/mcp: [I built an MCP server that catches when an AI assistant hallucinates a package name](https://www.reddit.com/r/mcp/comments/1wthovb/i_built_an_mcp_server_that_catches_when_an_ai/); DEV: [Gemma hallucinated 29 npm/PyPI packages. I built a tool to catch them](https://dev.to/imarpan/gemma-hallucinated-29-npmpypi-packages-i-built-a-tool-to-catch-them-p1d); [Slopsquatting, measured](https://dev.to/rxslice/slopsquatting-measured-383-of-2532-ai-package-suggestions-didnt-exist-l05). Each covers one ecosystem or one entry point.
- **The ecosystem is reacting with cooldowns.** npm, pnpm, Yarn, Bun, pip and uv all gained "minimum release age" settings in 2025-2026 so brand-new versions are held back ([overview](https://www.devanshuverma.in/blog/minimum-release-age-package-managers-complete-guide), [pnpm blog](https://pnpm.io/blog)). Cooldowns help with fresh malicious *versions*; they do not tell you that the *name* your assistant gave you never existed, is one letter off `requests`, or is a security placeholder.

Malware feeds catch a package after someone reports it; cooldowns delay new versions. realdeps answers the question that comes first, for every ecosystem at once, wherever the name appears: *is this the real package?*

<p align="center">
  <img src="assets/terminal-scan.webp" alt="realdeps scan output on the demo project: BLOCK lodahs (npm security placeholder, did you mean lodash), BLOCK huggingface-cli (does not exist on PyPI), BLOCK python-dateutils (typo of python-dateutil), WARN react-codeshift (15 downloads last week, in SKILL.md), WARN tsc (not TypeScript)" width="900">
</p>

## Install

```bash
go install github.com/celaldrg/realdeps@latest
```

or download a prebuilt binary for Linux, macOS or Windows (x86_64 and arm64) from the [latest release](https://github.com/celaldrg/realdeps/releases/latest). Zero dependencies: the binary only talks to the public registry APIs.

## Quick start

```bash
# Everything in this repo: manifests, READMEs, skills, scripts, CI
realdeps scan

# One command, before you (or your agent) run it
realdeps cmd pip install fastapi huggingface-cli

# Specific names
realdeps check npm:react-codeshift pypi:python-dateutils crates:serdee
```

Exit code `1` means something was blocked (`--fail-on warn` to be stricter, `--fail-on never` to only report).

## Put it in front of your coding agent

The hook reads the tool call the agent is about to make. Commands that install nothing pass instantly and offline. A blocked install exits with code 2, which both agents treat as "refuse and show this message to the model", so the agent learns the name was wrong instead of retrying blindly.

**Claude Code** (`.claude/settings.json` or `~/.claude/settings.json`):

```json
{
  "hooks": {
    "PreToolUse": [
      { "matcher": "Bash", "hooks": [{ "type": "command", "command": "realdeps hook --agent claude" }] }
    ]
  }
}
```

Warnings (new, little-used, deprecated) are not blocked: Claude Code asks you to approve the command, with realdeps' reason attached.

**Gemini CLI** (`.gemini/settings.json`): `realdeps hook print-config gemini` prints the `BeforeTool` block.

**Any agent or terminal**: guard the installers themselves.

```bash
echo 'eval "$(realdeps shell-init bash)"' >> ~/.bashrc   # or zsh
```

`npm`, `npx`, `pnpm`, `yarn`, `bun`, `pip`, `uv`, `uvx`, `pipx`, `poetry`, `pdm`, `cargo`, `go` and `gem` are checked first; `command pip install ...` bypasses the guard once.

## In CI

```yaml
- uses: celaldrg/realdeps@v0.1.0
  with:
    sarif: realdeps.sarif          # optional, for code scanning annotations
- uses: github/codeql-action/upload-sarif@v3
  if: always()
  with:
    sarif_file: realdeps.sarif
```

A pull request that adds `python-dateutils` to `requirements.txt` or an `npx` line with a made-up package to a skill file fails the check, with the line annotated.

## Checks

| Code | Level | Meaning |
|---|---|---|
| `not-found` | block | The name is not on the registry: hallucinated, or a typo. Anyone could register it. |
| `unpublished` | block | npm: the package was unpublished, so the name is free to re-register. |
| `security-holder` | block | npm replaced a malicious package with a `0.0.1-security` placeholder (`lodahs` still gets about 9,000 downloads a week). |
| `yanked` | block | Every release is yanked (PyPI, crates.io). |
| `brand-new` | block | First published in the last 7 days and barely downloaded. Hallucinated names are registered within days. |
| `lookalike` | warn / block | 1-2 edits, or only separators, away from a top package (`reqeusts`, `es-lint`). Blocks when also new, obscure or an empty `0.0.0` stub. |
| `install-script` | block | Runs `preinstall`/`install`/`postinstall` and is new or barely used. |
| `binary-trap` | warn | A command name that belongs to a different package: `npx tsc`, `pip install sklearn`, `bs4`, `yaml`, `cv2`, `PIL`, `dotenv`. |
| `new` | warn | First published in the last 30 days. |
| `low-adoption` | warn | Under 100 downloads last week (npm, PyPI) or 1,000 ever (crates.io, RubyGems). |
| `deprecated` | warn | Marked deprecated by its maintainer. |
| `no-source` | warn | New or obscure and links no source repository. |
| `not-found-scoped` | warn | npm scoped name not on the public registry: probably private. Allow it in config. |

Packages in the embedded top lists (10,000 npm, 8,000 PyPI, 1,000 crates.io) pass without a network call.

## What it reads

| Source | Files |
|---|---|
| npm | `package.json` (dependencies, dev, optional, peer; `npm:` aliases resolved; `file:`, `workspace:`, git and URL specs skipped) |
| PyPI | `requirements*.txt`, `*.in`, `pyproject.toml` (PEP 621, optional deps, dependency groups, build requires, Poetry groups, uv dev deps) |
| crates.io | `Cargo.toml` (all dependency tables, `[dependencies.x]` form, renames; path, git and workspace deps skipped) |
| Go | `go.mod` (local `replace` targets skipped; sub-packages resolved to their module) |
| RubyGems | `Gemfile`, `*.gemspec` |
| Commands | Markdown (fenced shell blocks and inline code), `SKILL.md`, `.mdc` rules, `.sh`, Dockerfiles, Makefiles, CI YAML `run:`/`script:` blocks |

Install commands understood: `npm i/install/exec`, `npx`, `pnpm add/dlx`, `yarn add/dlx`, `bun add`, `bunx`, `pip/pip3 install`, `python -m pip`, `uv add`, `uv pip install`, `uv tool`, `uvx` (incl. `--from`, `--with`), `pipx`, `poetry add`, `pdm add`, `cargo add/install`, `go get/install/run pkg@v`, `gem install`, `bundle add`, through `sudo`, env prefixes, `&&` chains and line continuations. Placeholders such as `<package>` or `your-package` are ignored.

## Configuration

Optional `.realdeps.json` in the directory you run from:

```json
{
  "allow": ["npm:@acme/*", "pypi:acme-internal-*", "brand-new-but-ours"],
  "fail_on": "block",
  "policy": { "new_days": 30, "brand_new_days": 7, "min_weekly": 100, "min_total": 1000 }
}
```

Answers are cached for 24 hours (missing names for 1 hour, because a squatter can claim them at any moment) under your user cache directory. `--offline` uses only the top lists and the cache. `REALDEPS_NPM_URL`, `REALDEPS_PYPI_URL`, `REALDEPS_CRATES_URL`, `REALDEPS_GOPROXY_URL` and `REALDEPS_GEMS_URL` point it at a mirror.

Output: `--format text` (default), `json`, or `sarif` (2.1.0).

## How it decides

```
manifests ─┐
docs/skills├─► package refs ─► dedupe ─► allow list ─► top-list fast path ─► cache ─► registry APIs
commands  ─┘                                                                       │
                                                         exists? created? downloads? scripts? yanked? deprecated?
                                                                                   │
                                          lookalike search (Damerau-Levenshtein vs 19k top names) + command traps
                                                                                   │
                                                              block / warn / ok  ──► text · JSON · SARIF · hook
```

Data sources: `registry.npmjs.org` and `api.npmjs.org` (weekly downloads), `pypi.org` JSON API and `pypistats.org`, `crates.io` API, `proxy.golang.org`, `rubygems.org` API. Only package names are sent; your code never leaves the machine.

## Limitations

- Go modules are judged on existence only: the module proxy knows tag times, not when a repository first appeared, and has no download counts.
- PyPI download counts come from pypistats.org, which can be slow or rate-limited; when it does not answer, age and existence checks still apply.
- A brand-new package that you really want will be blocked until it is a week old or until you allow it. That is the point, but it is a trade-off.
- realdeps does not scan package contents for malware. Pair it with a malware feed or a registry proxy if you need that.

## Development

```bash
go test -race ./...          # unit tests run against a fake registry, no network
go build -o realdeps . && ./realdeps scan examples/agent-app
```

The demo project in [`examples/agent-app`](examples/agent-app) is also CI's live smoke test against the real registries.

## License

[MIT](LICENSE)
