# Changelog

## v0.1.0 (2026-12-14)

First release.

- `realdeps scan`: package.json, requirements*.txt, pyproject.toml (PEP 621, dependency groups, Poetry, uv), Cargo.toml, go.mod, Gemfile and gemspecs, plus install commands inside Markdown, agent skills, rules files, shell scripts, Dockerfiles and CI YAML.
- `realdeps cmd` and `realdeps check` for single commands and packages.
- `realdeps hook` for Claude Code (PreToolUse) and Gemini CLI (BeforeTool); `realdeps shell-init` guards installers in bash and zsh.
- Checks: not-found, unpublished, security-holder, yanked, brand-new, new, low-adoption, lookalike (typosquat against the top 10,000 npm, 8,000 PyPI and 1,000 crates.io packages), install-script, deprecated, no-source.
- Text, JSON and SARIF output; GitHub Action; on-disk cache and `--offline` mode.
