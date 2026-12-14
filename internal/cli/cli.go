// Package cli implements the realdeps command line.
package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/celaldrg/realdeps/internal/cache"
	"github.com/celaldrg/realdeps/internal/cmdparse"
	"github.com/celaldrg/realdeps/internal/eco"
	"github.com/celaldrg/realdeps/internal/manifest"
	"github.com/celaldrg/realdeps/internal/registry"
	"github.com/celaldrg/realdeps/internal/report"
	"github.com/celaldrg/realdeps/internal/scan"
	"github.com/celaldrg/realdeps/internal/verdict"
)

// Version is the release version.
var Version = "0.1.0"

const usage = `realdeps: catch hallucinated, slopsquatted and brand-new packages
before you or your AI coding agent install them.

Usage:
  realdeps scan [path...]          check manifests, READMEs, skills and scripts
  realdeps cmd <command...>        check an install command (pip install x, npx y, ...)
  realdeps check <eco:name>...     check packages directly (npm:left-pad pypi:requests)
  realdeps hook [--agent claude|gemini]
                                   pre-tool hook: reads the agent's tool call on stdin,
                                   exit 2 blocks the install and tells the agent why
  realdeps hook print-config <claude|gemini>
  realdeps shell-init [bash|zsh]   guard npm/npx/pip/uv/cargo/go/gem in your shell
  realdeps version

Flags (scan, cmd, check):
  --format text|json|sarif   output format (default text)
  --fail-on block|warn|never exit 1 at this level (default block)
  --no-docs                  scan: only manifests, skip Markdown and scripts
  --offline                  never touch the network (top lists + cache only)
  --no-cache                 ignore the on-disk cache
  --config FILE              config file (default ./.realdeps.json)
  -v                         also list packages that passed
  -q                         only print problems

Ecosystems: npm, PyPI, crates.io, Go modules, RubyGems.
`

type common struct {
	format, failOn, config   string
	noDocs, offline, noCache bool
	verbose, quiet           bool
}

func (c *common) bind(fs *flag.FlagSet) {
	fs.StringVar(&c.format, "format", "text", "")
	fs.StringVar(&c.failOn, "fail-on", "", "")
	fs.StringVar(&c.config, "config", "", "")
	fs.BoolVar(&c.noDocs, "no-docs", false, "")
	fs.BoolVar(&c.offline, "offline", false, "")
	fs.BoolVar(&c.noCache, "no-cache", false, "")
	fs.BoolVar(&c.verbose, "v", false, "")
	fs.BoolVar(&c.quiet, "q", false, "")
}

// parseInterleaved lets flags appear after positional arguments.
func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		if args[0] == "--" {
			return append(pos, args[1:]...), nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

// Run executes the CLI and returns the process exit code.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "scan":
		return runScan(args[1:], stdout, stderr)
	case "cmd":
		return runCmd(args[1:], stdout, stderr)
	case "check":
		return runCheck(args[1:], stdout, stderr)
	case "hook":
		return runHook(args[1:], stdin, stdout, stderr)
	case "shell-init":
		return runShellInit(args[1:], stdout, stderr)
	case "version", "--version", "-V":
		fmt.Fprintln(stdout, "realdeps", Version)
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "realdeps: unknown command %q\n\n%s", args[0], usage)
	return 2
}

func newChecker(c common, stderr io.Writer) (*scan.Checker, verdict.Level, bool) {
	cfg, err := scan.LoadConfig(c.config)
	if err != nil {
		fmt.Fprintln(stderr, "realdeps: config:", err)
		return nil, 0, false
	}
	pol := verdict.DefaultPolicy()
	if cfg.Policy != nil {
		pol = mergePolicy(pol, *cfg.Policy)
	}
	fo := c.failOn
	if fo == "" {
		fo = cfg.FailOn
	}
	if fo == "" {
		fo = "block"
	}
	failAt, ok := verdict.ParseLevel(fo)
	if !ok {
		fmt.Fprintln(stderr, "realdeps: --fail-on must be block, warn or never")
		return nil, 0, false
	}
	var ch *cache.Cache
	if !c.noCache {
		ch = cache.Open(cache.DefaultPath())
	}
	return &scan.Checker{
		Client: registry.New(Version),
		Cache:  ch,
		Opts:   scan.Options{Config: cfg, Policy: pol, Offline: c.offline, Concurrency: 8},
	}, failAt, true
}

func mergePolicy(base, o verdict.Policy) verdict.Policy {
	if o.NewDays > 0 {
		base.NewDays = o.NewDays
	}
	if o.BrandNewDays > 0 {
		base.BrandNewDays = o.BrandNewDays
	}
	if o.MinWeekly > 0 {
		base.MinWeekly = o.MinWeekly
	}
	if o.MinTotal > 0 {
		base.MinTotal = o.MinTotal
	}
	if o.TrustedWeekly > 0 {
		base.TrustedWeekly = o.TrustedWeekly
	}
	if o.TrustedTotal > 0 {
		base.TrustedTotal = o.TrustedTotal
	}
	return base
}

func emit(c common, rs []verdict.Result, m report.Meta, stdout, stderr io.Writer, failAt verdict.Level) int {
	m.Version, m.Verbose, m.Quiet = Version, c.verbose, c.quiet
	switch c.format {
	case "json":
		report.JSON(stdout, rs, m)
	case "sarif":
		report.SARIF(stdout, rs, m)
	case "text", "":
		m.Color = report.UseColor(stdout)
		report.Text(stdout, rs, m)
	default:
		fmt.Fprintln(stderr, "realdeps: --format must be text, json or sarif")
		return 2
	}
	if scan.Worst(rs) >= failAt {
		return 1
	}
	return 0
}

func runScan(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	c.bind(fs)
	roots, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(roots) == 0 {
		roots = []string{"."}
	}
	ck, failAt, ok := newChecker(c, stderr)
	if !ok {
		return 2
	}
	start := time.Now()
	deps, files, err := manifest.Walk(roots, !c.noDocs)
	if err != nil {
		fmt.Fprintln(stderr, "realdeps:", err)
		return 2
	}
	rs := ck.Check(context.Background(), deps)
	if ck.Cache != nil {
		_ = ck.Cache.Save()
	}
	m := report.Meta{Duration: time.Since(start)}
	for _, f := range files {
		if f.Kind >= manifest.KindMarkdown {
			m.Docs++
		} else {
			m.Files++
		}
	}
	return emit(c, rs, m, stdout, stderr, failAt)
}

func hitsToDeps(hits []cmdparse.Hit) []eco.Dep {
	deps := make([]eco.Dep, 0, len(hits))
	for _, h := range hits {
		deps = append(deps, eco.Dep{Eco: h.Eco, Name: h.Name})
	}
	return deps
}

func runCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cmd", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	c.bind(fs)
	command := fs.String("c", "", "")
	// Flags for realdeps must come before the command; everything else is the command.
	if err := fs.Parse(args); err != nil {
		return 2
	}
	line := *command
	if line == "" {
		line = shellJoin(fs.Args())
	}
	if strings.TrimSpace(line) == "" {
		fmt.Fprintln(stderr, "realdeps cmd: give a command, e.g. realdeps cmd pip install requests")
		return 2
	}
	ck, failAt, ok := newChecker(c, stderr)
	if !ok {
		return 2
	}
	hits := cmdparse.Parse(line)
	if len(hits) == 0 {
		if !c.quiet {
			fmt.Fprintln(stdout, "realdeps: no registry packages in this command")
		}
		return 0
	}
	start := time.Now()
	rs := ck.Check(context.Background(), hitsToDeps(hits))
	if ck.Cache != nil {
		_ = ck.Cache.Save()
	}
	return emit(c, rs, report.Meta{Duration: time.Since(start)}, stdout, stderr, failAt)
}

func shellJoin(args []string) string {
	q := make([]string, len(args))
	for i, a := range args {
		if a == "" || strings.ContainsAny(a, " \t'\"\\$&;|<>()*?") {
			q[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		} else {
			q[i] = a
		}
	}
	return strings.Join(q, " ")
}

func runCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	c.bind(fs)
	ecoFlag := fs.String("eco", "", "")
	names, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(names) == 0 {
		fmt.Fprintln(stderr, "realdeps check: give packages as eco:name, e.g. pypi:requests npm:left-pad")
		return 2
	}
	var deps []eco.Dep
	for _, n := range names {
		e, name := eco.Ecosystem(""), n
		if *ecoFlag != "" {
			ee, ok := eco.Parse(*ecoFlag)
			if !ok {
				fmt.Fprintf(stderr, "realdeps: unknown ecosystem %q\n", *ecoFlag)
				return 2
			}
			e = ee
		}
		if pfx, rest, ok := strings.Cut(n, ":"); ok {
			if ee, ok := eco.Parse(pfx); ok {
				e, name = ee, rest
			}
		}
		if e == "" {
			fmt.Fprintf(stderr, "realdeps: %q needs an ecosystem (npm:, pypi:, crates:, go:, gems:) or --eco\n", n)
			return 2
		}
		if !eco.ValidName(e, name) {
			fmt.Fprintf(stderr, "realdeps: %q is not a valid %s package name\n", name, e)
			return 2
		}
		deps = append(deps, eco.Dep{Eco: e, Name: name})
	}
	ck, failAt, ok := newChecker(c, stderr)
	if !ok {
		return 2
	}
	start := time.Now()
	rs := ck.Check(context.Background(), deps)
	if ck.Cache != nil {
		_ = ck.Cache.Save()
	}
	if !c.verbose && c.format == "text" {
		c.verbose = true // checking named packages: always show each answer
	}
	return emit(c, rs, report.Meta{Duration: time.Since(start)}, stdout, stderr, failAt)
}
