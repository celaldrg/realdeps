package popular

import (
	"testing"

	"github.com/celaldrg/realdeps/internal/eco"
)

func TestLookalike(t *testing.T) {
	cases := []struct {
		e          eco.Ecosystem
		name, want string
		kind       string
	}{
		{eco.PyPI, "reqeusts", "requests", "edit"},
		{eco.PyPI, "python-dateutils", "python-dateutil", "edit"},
		{eco.PyPI, "python_dateutil", "", ""}, // same package after PyPI normalization
		{eco.NPM, "lodahs", "lodash", "edit"},
		{eco.NPM, "expresss", "express", "edit"},
		{eco.Crates, "serdee", "serde", "edit"},
		{eco.NPM, "es-lint", "eslint", "separator"},
	}
	for _, c := range cases {
		m, ok := Lookalike(c.e, c.name)
		if c.want == "" {
			if ok {
				t.Errorf("%s: unexpected match %+v", c.name, m)
			}
			continue
		}
		if !ok || m.Name != c.want || m.Kind != c.kind {
			t.Errorf("Lookalike(%s) = %+v %v, want %s/%s", c.name, m, ok, c.want, c.kind)
		}
	}
	for _, popularName := range []string{"requests", "numpy", "react", "serde"} {
		for _, e := range []eco.Ecosystem{eco.PyPI, eco.NPM, eco.Crates} {
			if Rank(e, popularName) > 0 {
				if _, ok := Lookalike(e, popularName); ok {
					t.Errorf("popular %s:%s matched as lookalike", e, popularName)
				}
			}
		}
	}
	if _, ok := Lookalike(eco.NPM, "abc"); ok {
		t.Error("names under 4 chars must not match")
	}
}

func TestOSA(t *testing.T) {
	for _, c := range []struct {
		a, b string
		d    int
	}{{"lodash", "lodahs", 1}, {"kitten", "sitting", 3}, {"abc", "abc", 0}, {"ab", "ba", 1}} {
		if got := osa(c.a, c.b, 5); got != c.d {
			t.Errorf("osa(%s,%s)=%d want %d", c.a, c.b, got, c.d)
		}
	}
	if osa("aaaa", "bbbb", 1) != 2 {
		t.Error("limit cutoff should return limit+1")
	}
}

func TestSizes(t *testing.T) {
	if Size(eco.NPM) < 5000 || Size(eco.PyPI) < 5000 || Size(eco.Crates) < 500 {
		t.Fatalf("embedded lists too small: %d %d %d", Size(eco.NPM), Size(eco.PyPI), Size(eco.Crates))
	}
}
