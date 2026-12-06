# hop Constitution

## Core Principles

### I. Security First
All process execution MUST use `exec.CommandContext` with explicit argument slices — never shell strings or `exec.Command` without a context/timeout. User-provided input (repo names, paths, queries) SHALL be validated before passing to any subprocess (`git`, `code`, `open`, `xdg-open`, `fzf`). Shell injection is a show-stopper. This is non-negotiable.

### II. No Database
State MUST be derived from `hop.yaml` and the filesystem at request time. hop SHALL NOT introduce a database, cache file, or persistent state store. Every invocation re-reads the YAML and re-checks disk. If you can't derive it from these sources, you don't need it.

**Telemetry carve-out (the only exception).** The toolkit's shared usage ping (`github.com/sahil87/shll/src/telemetry`, started once from `main`) keeps files of its own: `~/.config/shll/telemetry.json` (the machine's install ID and the opt-out) with its `.lock` and `.disabled` sidecar files, and small markers with their `.lock` files (the last day sent, and when the notice was shown) under `~/.local/state/shll/telemetry/` (`$XDG_STATE_HOME/shll/telemetry/` when that is set to an absolute path). They belong to that library, not to hop. No `hop` command SHALL read them, or write them, to decide what it does. Every command's stdout and exit code MUST be the same whether or not they exist; the one thing that depends on them is the library's own one-time notice on stderr. This carve-out covers the telemetry sender's files and nothing else. It MUST NOT be widened, and it is not precedent for any other cache, marker, or state file.

### III. Convention Over Configuration
hop SHOULD derive values from conventions rather than requiring explicit configuration. Repo names from `hop.yaml` URL basenames (with `.git` stripped). Paths from `<dir>/<name>` joins (or `<code_root>/<org>/<name>` for convention-driven flat groups). The only required config is `hop.yaml` itself. New flags and env vars SHALL be added only when convention genuinely cannot suffice.

### IV. Wrap, Don't Reinvent
External tools (`git`, `fzf`, `yq` equivalents in Go, `code`, `open`, `xdg-open`) MUST be wrapped via internal packages, not reimplemented. For YAML, use a Go YAML library — do not parse by hand. For fzf, shell out — do not embed a fuzzy matcher. When a battle-tested tool does what you need, call it.

### V. Thin Justfile, Fab-Kit Build Pattern
The build system MUST mirror fab-kit's structure: `justfile` recipes are one-liners that delegate to `scripts/`. Logic, loops, and conditionals belong in shell scripts — the justfile is an index, not an implementation. Releases SHALL be cut by tagging `v*`, with a GitHub Actions workflow that builds cross-platform binaries, publishes a GitHub Release, and updates `homebrew-tap`. Local development uses `just build` and `just install` to populate a local cache.

### VI. Minimal Surface Area
hop is a locator. New top-level subcommands require explicit justification in the change's intake — "could this be a flag on an existing subcommand, or a separate tool?" must be answered "no" before adding one.

## Additional Constraints

### Test Integrity
Tests MUST conform to the implementation spec — never the other way around. When tests fail, the fix SHALL either (a) update the tests to match the spec, or (b) update the implementation to match the spec. Modifying implementation code solely to accommodate test fixtures or test infrastructure is prohibited. Specs are the source of truth; tests verify conformance to specs.

### Cross-Platform Behavior
Platform-specific code (e.g., `open` on Darwin vs `xdg-open` on Linux) MUST be isolated behind a small abstraction. The binary SHALL build and run on darwin-arm64, darwin-amd64, linux-arm64, and linux-amd64. Windows is not supported.

### Toolkit Standards

This tool is part of the shll toolkit and MUST conform to the toolkit's published standards. The standards are enumerated by running `shll standards` — each entry names what it governs; read one with `shll standards <name>`. Before changing the CLI surface, help output, README.md, or docs/site/, the change MUST be checked against the standards governing that surface. If shll is unavailable, the canonical sources are the sahil87/shll repository's docs/site/standards/ tree (rendered on https://shll.ai). Standards added or revised there bind this repo without further amendment to this constitution.

## Governance

**Version**: 1.3.0 | **Ratified**: 2026-05-03 | **Last Amended**: 2026-12-06
