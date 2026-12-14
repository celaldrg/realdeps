// Command realdeps catches hallucinated, slopsquatted and brand-new packages
// before you or your AI coding agent install them.
package main

import (
	"os"

	"github.com/celaldrg/realdeps/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
