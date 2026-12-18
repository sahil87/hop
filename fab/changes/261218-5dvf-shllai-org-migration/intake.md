# Intake: Migrate hop CLI hints, starter config, and docs to shllai org

**Change**: 261218-5dvf-shllai-org-migration
**Created**: 2026-12-18

## Origin

> Execute step O1 (Replace deprecated brew hints (resolve.go, update.go) with shll.ai/install, update starter.yaml & docs to shllai/*) of the plan at /home/sahil/code/shllai/hexokit/fab/plans/sahil/26-12-18-shllai-org-migration.md. Read the whole plan first (Decisions and Rules bind you), then implement only the O1 Brief.

Initiated via `/fab-new` as step **O1** of the cross-toolkit GitHub org migration plan (`sahil87` → `shllai`, where `sahil87/shll` was renamed to `shllai/shll-cli` and `sahil87/homebrew-tap` is frozen/deprecated under `sahil87`). All binding decisions from the plan's *Decisions Already Taken*, *Rules for the Operator*, and *O1 Brief* are captured below verbatim so the downstream apply/plan agent has complete context.

## Why

1. **Problem**: All HexoKit/shll toolkit repositories were transferred from `github.com/sahil87/*` to `github.com/shllai/*` (with `sahil87/shll` renamed to `shllai/shll-cli`), and `sahil87/homebrew-tap` is now frozen/deprecated in favor of direct GitHub Release installs via `shll` (`https://shll.ai/install`). However, `hop` still emits deprecated `brew install sahil87/tap/*` hints from the CLI (`resolve.go`, `update.go`), seeds `git@github.com:sahil87/hop.git` in `hop config init`'s embedded `starter.yaml`, and links to `github.com/sahil87/*` and "via Homebrew" install prose across `README.md`, `docs/site/*.md`, embedded `src/cmd/hop/skill.md`, and `fab/project/constitution.md`.
2. **Consequence of inaction**: Users hitting missing-`wt` errors or running `hop update` on a dev build are directed to a frozen Homebrew tap instead of `shll install` / `https://shll.ai/install`; new `hop config init` files seed a redirected `sahil87/hop.git` SSH remote; and `hexokit-website`'s `Refresh: README` job (post-merge step `RW`) would continue pulling stale `sahil87/*` links and obsolete Homebrew install prose onto `hexokit.com`.
3. **Approach**: Replace all user-facing new-install hints with `shll install wt` / `https://shll.ai/install`, update `starter.yaml` and all documentation/skill/constitution links to `shllai/*` (`shllai/shll-cli` for the `shll` repository), while preserving `brewFormula = "sahil87/tap/hop"` strictly for legacy `/Cellar/` Homebrew detection/fallback and leaving Go module paths untouched per the cross-repo migration plan's phase boundary.

## What Changes

### 1. Replace deprecated Homebrew hint for missing `wt` (`src/cmd/hop/resolve.go`)

Update `wtMissingHint` at `src/cmd/hop/resolve.go:21` (shared by `cmd/hop/open.go`, `cmd/hop/ls.go`, and `cmd/hop/resolve.go`):

```go
// Before:
const wtMissingHint = "hop: wt is not installed. Install it: brew install sahil87/tap/wt"

// After:
const wtMissingHint = "hop: wt is not installed. Install it: shll install wt (or https://shll.ai/install)"
```

- Conforms to `shll standards install-composition` (missing-sibling actionable install hint using `shll install`, no per-formula `brew install`) and preserves the existing `hop: <tool> is not installed. Install it: ...` shape.
- Leave `fzfMissingHint` (`src/cmd/hop/resolve.go:24`, `brew install fzf (macOS) or apt install fzf (Debian)`) untouched — `fzf` is Homebrew core, unrelated to `sahil87/tap`.
- **Tests**: `src/cmd/hop/ls_test.go` (lines 187, 362) and `src/cmd/hop/resolve_test.go` (line 472) already assert against `wtMissingHint`. Add a direct content check in `src/cmd/hop/resolve_test.go` asserting `wtMissingHint` contains `shll install wt` and `https://shll.ai/install` and does NOT contain `brew install` or `sahil87/tap`.

### 2. Replace deprecated Homebrew hint on dev-build `hop update` (`src/internal/update/update.go`)

Update the dev-build / unmanaged binary manual-install hint at `src/internal/update/update.go:113-117`:

```go
// Before:
if !shllManaged && !brewInstalled {
	fmt.Fprintf(out, "hop %s was not installed via shll or Homebrew.\n", currentVersion)
	fmt.Fprintln(out, "Update manually, or install via shll (https://shll.ai/install) or Homebrew (brew install "+brewFormula+").")
	return nil
}

// After:
if !shllManaged && !brewInstalled {
	fmt.Fprintf(out, "hop %s was not installed via shll or Homebrew.\n", currentVersion)
	fmt.Fprintln(out, "Update manually, or install via shll (https://shll.ai/install).")
	return nil
}
```

- **MUST KEEP** `brewFormula = "sahil87/tap/hop"` at `src/internal/update/update.go:33` and the standalone `/Cellar/` Homebrew fallback (`runBrewFallback`, `brew info --json=v2 sahil87/tap/hop`, `brew upgrade sahil87/tap/hop`) completely unchanged per Plan Decisions.
- **Tests (`src/internal/update/update_test.go`)**: Update `TestRunDevBuildDegradesCleanly` (lines 135–143) to remove `"brew install sahil87/tap/hop"` from expected substrings, keep `"v0.0.3 was not installed via shll or Homebrew"` and `"https://shll.ai/install"`, and assert that stdout does NOT contain `"brew install"` or `"sahil87/tap"`. Keep `TestRunBrewTimeoutPolicy` (lines 354, 376) asserting `sahil87/tap/hop` untouched.

### 3. Update embedded starter config (`src/internal/config/starter.yaml`)

Update line 15 of `src/internal/config/starter.yaml`:

```yaml
# Before:
repos:
  default:
    - git@github.com:sahil87/hop.git    # the locator tool itself

# After:
repos:
  default:
    - git@github.com:shllai/hop.git    # the locator tool itself
```

- **Tests (`src/internal/config/config_test.go`)**: Verify `TestStarterParses` and `TestWriteStarterCreatesFile` pass, and assert that `StarterContent()` contains `git@github.com:shllai/hop.git` and does NOT contain `sahil87`.

### 4. Update documentation, embedded skill bundle, and constitution

Update all user-facing links from `sahil87/*` to `shllai/*` (`shllai/shll-cli` for the `shll` repo) and drop obsolete "via Homebrew" install prose:

- **`README.md`**:
  - Line 5: badges and links `sahil87/hop` → `shllai/hop` (`img.shields.io/github/v/release/shllai/hop`, `img.shields.io/github/downloads/shllai/hop/total`, `img.shields.io/github/stars/shllai/hop?style=social`, `https://github.com/shllai/hop/releases`, `https://github.com/shllai/hop/stargazers`).
  - Line 12: `# install hop (+ shll) via Homebrew` → `# install hop (+ shll)`.
  - Line 17: `The first line installs hop (plus the shll meta-CLI) via Homebrew, handling tap trust automatically;` → `The first line installs hop (plus the shll meta-CLI) directly from GitHub Releases;`.
  - Line 33, 116–119, 123, 127, 131: update local example paths (`~/code/sahil87/webapp`, `/Users/sahil/code/sahil87/{webapp,fab-kit,wt,idea}`) to `shllai`.
  - Line 37: `[`wt`](https://github.com/sahil87/wt)` → `[`wt`](https://github.com/shllai/wt)`.
  - Line 90: `git clone https://github.com/sahil87/hop.git` → `git clone https://github.com/shllai/hop.git`.
  - Lines 221–222: `git@github.com:sahil87/hop.git` → `git@github.com:shllai/hop.git`, `git@github.com:sahil87/wt.git` → `git@github.com:shllai/wt.git`.
  - Line 247: `https://github.com/sahil87/shll/blob/main/src/telemetry/contract-v1.md` → `https://github.com/shllai/shll-cli/blob/main/src/telemetry/contract-v1.md`.
  - Lines 255–256: `https://github.com/sahil87/hop/blob/main/docs/specs/{cli-surface,config-resolution}.md` → `https://github.com/shllai/hop/blob/main/docs/specs/{cli-surface,config-resolution}.md`.
  - Keep line 3 (`https://hexokit.com`), line 85 (accurate description of `hop update` delegating to `shll update hop` with legacy `/Cellar/` Homebrew fallback), and `telemetry.hexokit.com` unchanged.
- **`docs/site/install.md`**:
  - Line 10: `# install hop (+ shll) via Homebrew` → `# install hop (+ shll)`.
  - Line 27: `Installs hop (plus the shll meta-CLI) via Homebrew under the hood, handling tap trust automatically.` → `Installs hop (plus the shll meta-CLI) directly from GitHub Releases.`.
  - Line 29: `[`wt`](https://github.com/sahil87/wt)` → `[`wt`](https://github.com/shllai/wt)`.
  - Line 34: `git clone https://github.com/sahil87/hop.git` → `git clone https://github.com/shllai/hop.git`.
  - Line 122: preserve the factual legacy standalone `/Cellar/` Homebrew fallback description (`brew upgrade sahil87/tap/hop`).
  - Line 128: `https://github.com/sahil87/hop/blob/main/docs/specs/{cli-surface,config-resolution}.md` → `https://github.com/shllai/hop/blob/main/docs/specs/{cli-surface,config-resolution}.md`.
- **`docs/site/skill.md` and synced `src/cmd/hop/skill.md`**:
  - Line 12: `[`wt`](https://github.com/sahil87/wt)` → `[`wt`](https://github.com/shllai/wt)`.
  - Run `./scripts/sync-skill.sh` (or `just sync-skill`) so embedded `src/cmd/hop/skill.md` matches `docs/site/skill.md` byte-for-byte (`TestSkillEmbedMatchesCanonical` in `src/cmd/hop/skill_test.go` enforces this).
- **`docs/site/workflows.md`**:
  - Line 50: `[`wt`](https://github.com/sahil87/wt)` → `[`wt`](https://github.com/shllai/wt)`.
  - Lines 56–58: `/Users/sahil/code/sahil87/{webapp,fab-kit,wt}` → `/Users/sahil/code/shllai/{webapp,fab-kit,wt}`.
  - Lines 156–157: `https://github.com/sahil87/hop/blob/main/docs/specs/{cli-surface,config-resolution}.md` → `https://github.com/shllai/hop/blob/main/docs/specs/{cli-surface,config-resolution}.md`.
- **`fab/project/constitution.md`**:
  - Line 37: `the sahil87/shll repository's docs/site/standards/ tree` → `the shllai/shll-cli repository's docs/site/standards/ tree`.
  - **MUST NOT alter** lines 8 & 13 (`github.com/sahil87/shll/src/telemetry` Go module path).

### 5. Explicit Out-of-Scope Guardrails (Binding)

- **Do NOT touch** `src/go.mod`, `src/go.sum`, or any Go import path (`module github.com/sahil87/hop`, `github.com/sahil87/shll/src/telemetry v0.2.1`).
- **Do NOT rename** `brewFormula = "sahil87/tap/hop"` in `src/internal/update/update.go:33` or its `/Cellar/` fallback tests.
- **Always use** `https://shll.ai/install` (never `hexokit.com/install`).
- **Verification**: Run `just test` (which runs `cd src && go test ./...`) and confirm all tests pass, including `TestSkillEmbedMatchesCanonical`, `TestStarterParses`, and `TestRunDevBuildDegradesCleanly`.

## Affected Memory

- `cli/subcommands`: (modify) Update documented `wtMissingHint` string (replacing `brew install sahil87/tap/wt` with `shll install wt (or https://shll.ai/install)`) and `hop update` dev-build manual-install hint string (removing `or Homebrew (brew install sahil87/tap/hop)`).
- `cli/match-resolution`: (modify) Update documented `wtMissingHint` error string in the failure table.
- `architecture/wrapper-boundaries`: (modify) Update documented `wtMissingHint` install command in the `wt` integration section (keep legacy `/Cellar/` `sahil87/tap/hop` fallback documentation intact).
- `config/init-bootstrap`: (modify) Update documented `starter.yaml` seeded URL from `git@github.com:sahil87/hop.git` to `git@github.com:shllai/hop.git`.
- `cli/telemetry`: (modify) Update telemetry contract URL from `github.com/sahil87/shll/...` to `github.com/shllai/shll-cli/...` (keep Go module path `github.com/sahil87/shll/src/telemetry` unchanged).
- `build/release-pipeline`: (modify) Update GitHub Actions URL from `https://github.com/sahil87/hop/actions` to `https://github.com/shllai/hop/actions` (keep historical `sahil87/homebrew-tap` and `sahil87/shll.ai` context accurate).

## Impact

- **Go source & embedded assets**: `src/cmd/hop/resolve.go`, `src/cmd/hop/skill.md`, `src/internal/update/update.go`, `src/internal/config/starter.yaml`.
- **Go unit tests**: `src/cmd/hop/resolve_test.go`, `src/internal/update/update_test.go`, `src/internal/config/config_test.go` (plus verification of `src/cmd/hop/skill_test.go` and `src/cmd/hop/ls_test.go`).
- **Docs & project governance**: `README.md`, `docs/site/install.md`, `docs/site/skill.md`, `docs/site/workflows.md`, `fab/project/constitution.md`.
- **No breaking changes**: CLI subcommands, flags, exit codes, JSON schemas, Go module paths, and legacy `/Cellar/` Homebrew fallback behavior remain unchanged.

## Open Questions

None — all design decisions and guardrails are settled by `/home/sahil/code/shllai/hexokit/fab/plans/sahil/26-12-18-shllai-org-migration.md` (Decisions Already Taken, Rules, and O1 Brief).

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Set `wtMissingHint` to `"hop: wt is not installed. Install it: shll install wt (or https://shll.ai/install)"` | O1 Brief #1 directs replacing `brew install sahil87/tap/wt` with `shll install wt` / `https://shll.ai/install`; preserves existing `hop: <tool> is not installed. Install it: ...` format and `shll standards install-composition` | S:90 R:95 A:90 D:85 |
| 2 | Certain | Set dev-build `hop update` hint to `"Update manually, or install via shll (https://shll.ai/install)."` and keep `brewFormula = "sahil87/tap/hop"` | Plan Decisions and O1 Brief #2 explicitly retire the `brew install sahil87/tap/hop` hint while preserving `brewFormula` for legacy `/Cellar/` Homebrew fallback | S:95 R:95 A:95 D:95 |
| 3 | Certain | Update `src/internal/config/starter.yaml` line 15 to `git@github.com:shllai/hop.git` | Explicitly specified in O1 Brief #3 | S:100 R:95 A:100 D:100 |
| 4 | Certain | Sync `src/cmd/hop/skill.md` from `docs/site/skill.md` via `./scripts/sync-skill.sh` | `TestSkillEmbedMatchesCanonical` in `src/cmd/hop/skill_test.go` enforces byte-for-byte parity between canonical and embedded skill bundles | S:90 R:100 A:100 D:100 |
| 5 | Certain | Keep Go module paths (`github.com/sahil87/hop`, `github.com/sahil87/shll/src/telemetry`), `fzfMissingHint`, and legacy `/Cellar/` Homebrew fallback docs/tests unchanged | Plan Decisions and O1 Brief #5 explicitly exclude Go module paths and legacy `sahil87/tap` fallback; `brew install fzf` is Homebrew core | S:100 R:95 A:100 D:100 |
| 6 | Confident | Update local example paths in `README.md` and `docs/site/workflows.md` (`sahil87` → `shllai`) while leaving unrelated unit-test fixture URLs untouched | Keeps user-facing doc examples consistent with the `shllai` org migration without churning internal test fixtures outside O1 Brief scope | S:65 R:85 A:80 D:70 |

6 assumptions (5 certain, 1 confident, 0 tentative, 0 unresolved).
