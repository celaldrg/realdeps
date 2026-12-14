package registry_test

import (
	"context"
	"testing"

	"github.com/celaldrg/realdeps/internal/eco"
	"github.com/celaldrg/realdeps/internal/registry"
	"github.com/celaldrg/realdeps/internal/testreg"
)

func TestLookup(t *testing.T) {
	testreg.Start(t)
	c := registry.New("test")
	ctx := context.Background()
	check := func(e eco.Ecosystem, name string) registry.Info {
		t.Helper()
		info, err := c.Lookup(ctx, e, name)
		if err != nil {
			t.Fatalf("%s:%s: %v", e, name, err)
		}
		return info
	}
	if i := check(eco.NPM, "chalk-fork"); !i.Exists || i.Downloads != 48000 || i.Repository == "" {
		t.Errorf("chalk-fork: %+v", i)
	}
	if i := check(eco.NPM, "fresh-agent-tool"); i.Created.IsZero() || len(i.InstallScripts) != 1 || i.Downloads != 9 {
		t.Errorf("fresh-agent-tool: %+v", i)
	}
	if i := check(eco.NPM, "@scope/pkg"); !i.Exists || i.Downloads != 70000 {
		t.Errorf("scoped: %+v", i)
	}
	if i := check(eco.NPM, "gone-pkg"); i.Exists || !i.Unpublished {
		t.Errorf("unpublished: %+v", i)
	}
	if i := check(eco.NPM, "never-existed-xyz"); i.Exists || i.Unpublished {
		t.Errorf("missing npm: %+v", i)
	}
	if i := check(eco.PyPI, "fastapi-helpers-pro"); !i.Exists || i.Downloads != 3 || i.Created.Year() != 2026 {
		t.Errorf("pypi new: %+v", i)
	}
	if i := check(eco.PyPI, "old-solid-lib"); i.Created.Year() != 2015 || i.Versions != 2 || i.Repository == "" {
		t.Errorf("pypi old: %+v", i)
	}
	if i := check(eco.PyPI, "huggingface-cli"); i.Exists {
		t.Errorf("pypi missing: %+v", i)
	}
	if i := check(eco.Crates, "tiny-crate"); !i.Exists || i.Downloads != 64 || i.DownloadsPeriod != "total" {
		t.Errorf("crate: %+v", i)
	}
	if i := check(eco.Go, "github.com/SomeOrg/tool/cmd/tool"); !i.Exists || i.Module != "github.com/SomeOrg/tool" || i.Created.Year() != 2021 {
		t.Errorf("go: %+v", i)
	}
	if i := check(eco.Go, "github.com/nobody/nothing"); i.Exists {
		t.Errorf("go missing: %+v", i)
	}
	if i := check(eco.Gems, "solid-gem"); !i.Exists || i.Downloads != 5000000 {
		t.Errorf("gem: %+v", i)
	}
}
