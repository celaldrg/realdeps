// Package scan checks a set of dependencies concurrently against registries.
package scan

import (
	"context"
	"encoding/json"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/celaldrg/realdeps/internal/cache"
	"github.com/celaldrg/realdeps/internal/eco"
	"github.com/celaldrg/realdeps/internal/popular"
	"github.com/celaldrg/realdeps/internal/registry"
	"github.com/celaldrg/realdeps/internal/verdict"
)

// Config is the optional .realdeps.json file.
type Config struct {
	Allow  []string        `json:"allow"` // "npm:@acme/*", "pypi:internal-*", or bare names
	Policy *verdict.Policy `json:"policy"`
	FailOn string          `json:"fail_on"`
}

// LoadConfig reads path, or ./.realdeps.json when path is empty.
func LoadConfig(p string) (Config, error) {
	var c Config
	explicit := p != ""
	if p == "" {
		p = ".realdeps.json"
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if !explicit && os.IsNotExist(err) {
			return c, nil
		}
		return c, err
	}
	return c, json.Unmarshal(b, &c)
}

// Allowed reports whether a package matches an allow pattern.
func (c Config) Allowed(e eco.Ecosystem, name string) bool {
	n := eco.Normalize(e, name)
	for _, pat := range c.Allow {
		pe, pn, ok := strings.Cut(pat, ":")
		if ok {
			if pee, okk := eco.Parse(pe); !okk || pee != e {
				continue
			}
		} else {
			pn = pat
		}
		pn = eco.Normalize(e, pn)
		if pn == n {
			return true
		}
		if m, _ := path.Match(pn, n); m {
			return true
		}
		if strings.HasSuffix(pn, "/*") && strings.HasPrefix(n, strings.TrimSuffix(pn, "*")) {
			return true
		}
	}
	return false
}

// Options controls a check run.
type Options struct {
	Config      Config
	Policy      verdict.Policy
	Offline     bool // never touch the network: popular list and cache only
	Concurrency int
	Now         time.Time
}

// Checker evaluates dependencies.
type Checker struct {
	Client *registry.Client
	Cache  *cache.Cache
	Opts   Options
}

// Check deduplicates deps and returns one result per package, worst first.
func (c *Checker) Check(ctx context.Context, deps []eco.Dep) []verdict.Result {
	type group struct {
		e    eco.Ecosystem
		name string
		locs []eco.Location
	}
	idx := map[string]*group{}
	var order []string
	for _, d := range deps {
		k := eco.Key(d.Eco, d.Name)
		g, ok := idx[k]
		if !ok {
			g = &group{e: d.Eco, name: d.Name}
			idx[k] = g
			order = append(order, k)
		}
		if d.File != "" {
			g.locs = append(g.locs, d.Location)
		}
	}
	now := c.Opts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	n := c.Opts.Concurrency
	if n <= 0 {
		n = 8
	}
	results := make([]verdict.Result, len(order))
	sem := make(chan struct{}, n)
	var wg sync.WaitGroup
	for i, k := range order {
		g := idx[k]
		wg.Add(1)
		go func(i int, k string, g *group) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r := c.one(ctx, k, g.e, g.name, now)
			r.Locations = g.locs
			results[i] = r
		}(i, k, g)
	}
	wg.Wait()
	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Level != results[j].Level {
			return results[i].Level > results[j].Level
		}
		if results[i].Eco != results[j].Eco {
			return results[i].Eco < results[j].Eco
		}
		return results[i].Name < results[j].Name
	})
	return results
}

func (c *Checker) one(ctx context.Context, key string, e eco.Ecosystem, name string, now time.Time) verdict.Result {
	if c.Opts.Config.Allowed(e, name) {
		return verdict.Result{Eco: e, Name: name, Allowed: true}
	}
	if rank := popular.Rank(e, name); rank > 0 && !verdict.IsTrap(e, name) {
		return verdict.Result{Eco: e, Name: name, Popular: rank}
	}
	if c.Cache != nil {
		if info, ok := c.Cache.Get(key, now, c.Opts.Offline); ok {
			return verdict.Evaluate(e, name, info, nil, c.Opts.Policy, now)
		}
	}
	if c.Opts.Offline {
		return verdict.Evaluate(e, name, registry.Info{}, errOffline, c.Opts.Policy, now)
	}
	info, err := c.Client.Lookup(ctx, e, name)
	if err == nil && c.Cache != nil {
		c.Cache.Put(key, info, now)
	}
	return verdict.Evaluate(e, name, info, err, c.Opts.Policy, now)
}

type offlineErr struct{}

func (offlineErr) Error() string { return "offline mode and not cached" }

var errOffline error = offlineErr{}

// Summary counts results by level.
type Summary struct {
	Total   int `json:"total"`
	Blocked int `json:"blocked"`
	Warned  int `json:"warned"`
	OK      int `json:"ok"`
}

// Summarize counts results.
func Summarize(rs []verdict.Result) Summary {
	s := Summary{Total: len(rs)}
	for _, r := range rs {
		switch r.Level {
		case verdict.Block:
			s.Blocked++
		case verdict.Warn:
			s.Warned++
		default:
			s.OK++
		}
	}
	return s
}

// Worst returns the highest level among results.
func Worst(rs []verdict.Result) verdict.Level {
	w := verdict.OK
	for _, r := range rs {
		if r.Level > w {
			w = r.Level
		}
	}
	return w
}
