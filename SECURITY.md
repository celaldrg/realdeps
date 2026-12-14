# Security policy

Please report vulnerabilities in realdeps privately through GitHub's
"Report a vulnerability" button on the Security tab of this repository.

realdeps only sends package names to the public registries it checks (npm,
PyPI, pypistats.org, crates.io, the Go module proxy, RubyGems). It never
uploads your code, file paths or environment. Point it at a mirror with the
`REALDEPS_*_URL` variables if even package names must stay inside your network.
