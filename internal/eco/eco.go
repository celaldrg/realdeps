// Package eco defines package ecosystems and dependency references.
package eco

import (
	"regexp"
	"strings"
)

// Ecosystem is a package registry family.
type Ecosystem string

const (
	NPM    Ecosystem = "npm"
	PyPI   Ecosystem = "pypi"
	Crates Ecosystem = "crates"
	Go     Ecosystem = "go"
	Gems   Ecosystem = "gems"
)

// All lists every supported ecosystem.
var All = []Ecosystem{NPM, PyPI, Crates, Go, Gems}

// Parse maps a user-supplied name or alias to an Ecosystem.
func Parse(s string) (Ecosystem, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "npm", "node", "js", "javascript", "ts", "typescript":
		return NPM, true
	case "pypi", "pip", "py", "python":
		return PyPI, true
	case "crates", "cargo", "rust", "crates.io", "crate":
		return Crates, true
	case "go", "golang", "gomod":
		return Go, true
	case "gems", "gem", "ruby", "rubygems":
		return Gems, true
	}
	return "", false
}

// Registry is the human name of the ecosystem's registry.
func (e Ecosystem) Registry() string {
	switch e {
	case NPM:
		return "npm"
	case PyPI:
		return "PyPI"
	case Crates:
		return "crates.io"
	case Go:
		return "the Go module proxy"
	case Gems:
		return "RubyGems"
	}
	return string(e)
}

var pySep = regexp.MustCompile(`[-_.]+`)

// Normalize returns the registry's canonical comparison form of a name.
func Normalize(e Ecosystem, name string) string {
	switch e {
	case PyPI:
		return pySep.ReplaceAllString(strings.ToLower(name), "-")
	case Crates:
		return strings.ReplaceAll(strings.ToLower(name), "_", "-")
	case NPM, Gems:
		return strings.ToLower(name)
	}
	return name
}

var (
	npmRe   = regexp.MustCompile(`^(@[A-Za-z0-9~][A-Za-z0-9._~-]*/)?[A-Za-z0-9~][A-Za-z0-9._~-]*$`)
	pyRe    = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]*[A-Za-z0-9])?$`)
	crateRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)
	gemRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	goRe    = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+(/[A-Za-z0-9._~+-]+)*$`)
)

var placeholders = map[string]bool{
	"package": true, "package-name": true, "pkg": true, "your-package": true, "my-package": true,
	"my-app": true, "foo": true, "bar": true, "baz": true, "example": true, "name": true,
	"package_name": true, "your-package-name": true, "some-package": true, "packagename": true,
	"module": true, "library": true, "lib": true, "xxx": true,
	// English words that leak in from prose ("pip install x or y")
	"or": true, "and": true, "the": true, "to": true, "then": true, "with": true, "via": true, "using": true,
	"from": true, "in": true, "on": true, "for": true, "your": true, "a": true, "an": true, "it": true,
	"this": true, "that": true, "is": true, "first": true, "again": true, "manually": true, "globally": true,
	"locally": true, "dependencies": true, "deps": true, "packages": true, "everything": true, "all": true,
}

// ValidName reports whether name is syntactically a real package name and not
// an obvious documentation placeholder.
func ValidName(e Ecosystem, name string) bool {
	if name == "" || len(name) > 214 || placeholders[strings.ToLower(name)] {
		return false
	}
	switch e {
	case NPM:
		return npmRe.MatchString(name)
	case PyPI:
		return pyRe.MatchString(name)
	case Crates:
		return crateRe.MatchString(name)
	case Gems:
		return gemRe.MatchString(name)
	case Go:
		return goRe.MatchString(name)
	}
	return false
}

// Location is where a dependency was referenced.
type Location struct {
	File string `json:"file"`
	Line int    `json:"line,omitempty"`
	Via  string `json:"via"` // manifest | command
}

// Dep is one package reference found in a manifest or an install command.
type Dep struct {
	Eco  Ecosystem `json:"ecosystem"`
	Name string    `json:"name"`
	Location
}

// Key identifies a package independent of where it was referenced.
func Key(e Ecosystem, name string) string { return string(e) + ":" + Normalize(e, name) }
