// Package popular embeds the most-downloaded package names of npm, PyPI and
// crates.io and finds lookalikes of them (typosquats and slopsquats).
package popular

import (
	"bufio"
	"embed"
	"strings"
	"sync"

	"github.com/celaldrg/realdeps/internal/eco"
)

//go:embed data/*.txt
var data embed.FS

type list struct {
	names []string        // display names, rank order
	norm  []string        // normalized names, same order
	set   map[string]bool // normalized
	bare  map[string]int  // separator-free form -> index
}

var (
	once  sync.Once
	lists = map[eco.Ecosystem]*list{}
)

func load() {
	files := map[eco.Ecosystem]string{eco.NPM: "data/npm.txt", eco.PyPI: "data/pypi.txt", eco.Crates: "data/crates.txt"}
	for e, f := range files {
		b, err := data.ReadFile(f)
		if err != nil {
			continue
		}
		l := &list{set: map[string]bool{}, bare: map[string]int{}}
		sc := bufio.NewScanner(strings.NewReader(string(b)))
		for sc.Scan() {
			n := strings.TrimSpace(sc.Text())
			if n == "" {
				continue
			}
			nn := eco.Normalize(e, n)
			if l.set[nn] {
				continue
			}
			l.names = append(l.names, n)
			l.norm = append(l.norm, nn)
			l.set[nn] = true
			if _, ok := l.bare[bare(nn)]; !ok {
				l.bare[bare(nn)] = len(l.names) - 1
			}
		}
		lists[e] = l
	}
}

func bare(s string) string {
	return strings.NewReplacer("-", "", "_", "", ".", "").Replace(s)
}

// Size returns how many popular names are embedded for e.
func Size(e eco.Ecosystem) int {
	once.Do(load)
	if l := lists[e]; l != nil {
		return len(l.names)
	}
	return 0
}

// Rank returns the 1-based popularity rank of name, or 0 if not in the list.
func Rank(e eco.Ecosystem, name string) int {
	once.Do(load)
	l := lists[e]
	if l == nil {
		return 0
	}
	n := eco.Normalize(e, name)
	if !l.set[n] {
		return 0
	}
	for i, x := range l.norm {
		if x == n {
			return i + 1
		}
	}
	return 0
}

// Match describes a popular package that name imitates.
type Match struct {
	Name     string `json:"name"`
	Rank     int    `json:"rank"`
	Distance int    `json:"distance"`
	Kind     string `json:"kind"` // separator | edit | scope
}

// Lookalike finds the most popular package that name is one or two edits away
// from (or identical to apart from separators). Popular names never match.
func Lookalike(e eco.Ecosystem, name string) (Match, bool) {
	once.Do(load)
	l := lists[e]
	if l == nil {
		return Match{}, false
	}
	n := eco.Normalize(e, name)
	if l.set[n] {
		return Match{}, false
	}
	if i, ok := l.bare[bare(n)]; ok {
		return Match{l.names[i], i + 1, 0, "separator"}, true
	}
	// "@evil/lodash" or "@types-lodash" style: an unscoped popular name under a foreign scope
	if e == eco.NPM && strings.HasPrefix(n, "@") {
		if _, rest, ok := strings.Cut(n, "/"); ok && l.set[rest] {
			for i, x := range l.norm {
				if x == rest && i < 2000 {
					return Match{l.names[i], i + 1, 0, "scope"}, true
				}
			}
		}
	}
	core := n
	if len([]rune(core)) < 4 {
		return Match{}, false
	}
	maxD := 1
	if len(core) >= 9 {
		maxD = 2
	}
	best, bestD := -1, maxD+1
	for i, x := range l.norm {
		if abs(len(x)-len(core)) > maxD || len(x) < 4 {
			continue
		}
		if d := osa(core, x, bestD-1); d < bestD {
			best, bestD = i, d
			if d == 1 {
				break // most popular single-edit neighbor wins
			}
		}
	}
	if best < 0 {
		return Match{}, false
	}
	return Match{l.names[best], best + 1, bestD, "edit"}, true
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// osa is the optimal-string-alignment (Damerau-Levenshtein) distance,
// returning limit+1 as soon as the distance must exceed limit.
func osa(a, b string, limit int) int {
	ra, rb := []rune(a), []rune(b)
	if abs(len(ra)-len(rb)) > limit {
		return limit + 1
	}
	prev2 := make([]int, len(rb)+1)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		rowMin := cur[0]
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			v := min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				v = min(v, prev2[j-2]+1)
			}
			cur[j] = v
			rowMin = min(rowMin, v)
		}
		if rowMin > limit {
			return limit + 1
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(rb)]
}
