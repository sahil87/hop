# Plan: Migrate hop CLI hints, starter config, and docs to shllai org

**Change**: 261218-5dvf-shllai-org-migration
**Intake**: `intake.md`

## Requirements

### CLI Hints: Missing `wt` and Dev-Build `hop update`

#### R1: Replace deprecated Homebrew `wt` install hint
`wtMissingHint` in `src/cmd/hop/resolve.go` MUST direct users to `shll install wt (or https://shll.ai/install)` instead of `brew install sahil87/tap/wt`, while preserving the existing `hop: wt is not installed. Install it: ...` format across all `wt`-dependent subcommands (`open`, `ls --trees`, worktree-suffixed resolution). `fzfMissingHint` MUST remain unchanged.

- **GIVEN** `wt` is not on `PATH`
- **WHEN** a user invokes `hop <name> open`, `hop <name>/<wt> where`, or `hop ls --trees`
- **THEN** stderr outputs `hop: wt is not installed. Install it: shll install wt (or https://shll.ai/install)` and exits 1
- **AND** stderr does NOT mention `brew install` or `sahil87/tap`

#### R2: Replace deprecated Homebrew hint in dev-build `hop update` while preserving legacy Cellar fallback
`update.Run` in `src/internal/update/update.go` MUST print `"Update manually, or install via shll (https://shll.ai/install)."` for unmanaged/dev builds (neither `shll`-managed nor `/Cellar/` Homebrew), removing the deprecated `or Homebrew (brew install sahil87/tap/hop)` clause. `brewFormula = "sahil87/tap/hop"` MUST remain unchanged for legacy `/Cellar/` Homebrew fallback (`brew info --json=v2 sahil87/tap/hop` and `brew upgrade sahil87/tap/hop`).

- **GIVEN** a `hop` binary that is neither `shll`-managed nor installed under `/Cellar/`
- **WHEN** `update.Run("v0.0.3", false, &stdout, &stderr)` runs
- **THEN** stdout contains `"v0.0.3 was not installed via shll or Homebrew"` and `"https://shll.ai/install"`
- **AND** stdout does NOT contain `"brew install"` or `"sahil87/tap"`
- **AND** legacy `/Cellar/` Homebrew fallback continues invoking `brew info --json=v2 sahil87/tap/hop` and `brew upgrade sahil87/tap/hop`

### Config: Embedded Starter Template

#### R3: Update `starter.yaml` seeded repository URL to `shllai/hop`
`src/internal/config/starter.yaml` MUST seed `git@github.com:shllai/hop.git` instead of `git@github.com:sahil87/hop.git` under `repos.default` and continue to parse cleanly via `config.Load`.

- **GIVEN** a fresh machine with no `hop.yaml`
- **WHEN** `config.WriteStarter` writes the embedded starter file
- **THEN** the written file contains `git@github.com:shllai/hop.git`, does NOT contain `sahil87`, and parses cleanly via `config.Load`

### Documentation & Governance: `shllai/*` Org Migration

#### R4: Migrate docs, embedded skill bundle, and constitution standards pointer to `shllai/*`
`README.md`, `docs/site/install.md`, `docs/site/workflows.md`, `docs/site/skill.md`, synced `src/cmd/hop/skill.md`, and `fab/project/constitution.md` (Toolkit Standards pointer) MUST update `sahil87/*` GitHub links to `shllai/*` (`shllai/shll-cli` for `shll`), drop obsolete "via Homebrew" install prose, and use `https://shll.ai/install` as the canonical install URL. `src/cmd/hop/skill.md` MUST stay byte-for-byte identical to `docs/site/skill.md`.

- **GIVEN** updated `README.md`, `docs/site/{install,skill,workflows}.md`, synced `src/cmd/hop/skill.md`, and `fab/project/constitution.md`
- **WHEN** inspecting those files and running `TestSkillEmbedMatchesCanonical`
- **THEN** badges, clone URLs, spec links, `wt` links, telemetry contract link (`shllai/shll-cli`), and Toolkit Standards repo pointer (`shllai/shll-cli`) reference `shllai/*`, no "via Homebrew" install prose remains, and `TestSkillEmbedMatchesCanonical` passes

### Guardrails: Phase Boundary Preservation

#### R5: Preserve Go module paths, telemetry imports, and legacy Homebrew fallback
`src/go.mod`, `src/go.sum`, all Go `github.com/sahil87/hop/...` and `github.com/sahil87/shll/src/telemetry` import paths (including `fab/project/constitution.md` telemetry carve-out lines), `brewFormula = "sahil87/tap/hop"`, and `fzfMissingHint` MUST remain untouched, and the full Go test suite MUST pass.

- **GIVEN** all O1 changes applied
- **WHEN** running `git diff` against base and `just test`
- **THEN** `src/go.mod` and `src/go.sum` have zero changes, `brewFormula = "sahil87/tap/hop"` and `fzfMissingHint` are unchanged, and `just test` exits 0

### Non-Goals

- Migrating Go module paths (`module github.com/sahil87/hop`, `github.com/sahil87/shll/src/telemetry v0.2.1`) — explicitly deferred to a separate coordinated cross-repo phase.
- Renaming `sahil87/tap/hop` in legacy `/Cellar/` Homebrew detection/fallback code or tests — `github.com/shllai/homebrew-tap` does not exist; `sahil87/homebrew-tap` stays frozen under `sahil87`.
- Churning unrelated internal unit-test fixture git URLs (`repos_test.go`, `yamled_test.go`, `config_add_test.go`, `config_rm_test.go`, `ls_test.go`, `pull_test.go`, etc.) not tied to `starter.yaml`, `wtMissingHint`, or `update.Run`.

## Tasks

### Phase 1: Core Implementation

- [x] T001 [P] Update `wtMissingHint` in `src/cmd/hop/resolve.go` to `"hop: wt is not installed. Install it: shll install wt (or https://shll.ai/install)"` and add explicit content assertions in `src/cmd/hop/resolve_test.go` <!-- R1 -->
- [x] T002 [P] Update dev-build manual-install hint in `src/internal/update/update.go` (preserving `brewFormula = "sahil87/tap/hop"`) and update `TestRunDevBuildDegradesCleanly` in `src/internal/update/update_test.go` <!-- R2 -->
- [x] T003 [P] Update `src/internal/config/starter.yaml` line 15 to `git@github.com:shllai/hop.git` and add content assertions in `src/internal/config/config_test.go` <!-- R3 -->

### Phase 2: Documentation, Sync & Verification

- [x] T004 Update `README.md`, `docs/site/install.md`, `docs/site/workflows.md`, `docs/site/skill.md`, sync `src/cmd/hop/skill.md` via `./scripts/sync-skill.sh`, and update `fab/project/constitution.md` line 37 to `shllai/shll-cli` <!-- R4 -->
- [x] T005 Verify out-of-scope guardrails (`src/go.mod`, `src/go.sum`, `brewFormula`, `fzfMissingHint`, constitution telemetry module paths) and run `just test` <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `src/cmd/hop/resolve.go` defines `wtMissingHint` as `"hop: wt is not installed. Install it: shll install wt (or https://shll.ai/install)"` and `fzfMissingHint` is unchanged
- [x] A-002 R2: `src/internal/update/update.go` dev-build hint prints `"Update manually, or install via shll (https://shll.ai/install)."` with no `brew install` reference, while `brewFormula = "sahil87/tap/hop"` is preserved
- [x] A-003 R3: `src/internal/config/starter.yaml` seeds `git@github.com:shllai/hop.git` and contains no `sahil87` references
- [x] A-004 R4: `README.md`, `docs/site/install.md`, `docs/site/workflows.md`, `docs/site/skill.md`, `src/cmd/hop/skill.md`, and `fab/project/constitution.md` line 37 use `shllai/*` (`shllai/shll-cli` for `shll`) and drop obsolete "via Homebrew" install prose
- [x] A-005 R5: `src/go.mod`, `src/go.sum`, Go import paths, and constitution telemetry Go module references remain untouched

### Behavioral Correctness

- [x] A-006 R1: `src/cmd/hop/resolve_test.go`, `src/cmd/hop/ls_test.go`, and `src/cmd/hop/open_test.go` pass and verify `wtMissingHint` contains `shll install wt` and `https://shll.ai/install` and excludes `brew install` / `sahil87/tap`
- [x] A-007 R2: `TestRunDevBuildDegradesCleanly` verifies stdout includes `https://shll.ai/install` and excludes `brew install` / `sahil87/tap`, while `TestRunBrewTimeoutPolicy` still verifies legacy `sahil87/tap/hop` fallback invocations

### Removal Verification

- [x] A-008 R1: Zero occurrences of `brew install sahil87/tap/wt` remain in `src/`
- [x] A-009 R2: Zero occurrences of `brew install sahil87/tap/hop` remain in `src/`
- [x] A-010 R4: Zero occurrences of `via Homebrew` install prose remain in `README.md` or `docs/site/install.md`

### Scenario Coverage

- [x] A-011 R3: `TestStarterParses` in `src/internal/config/config_test.go` passes and confirms `StarterContent()` contains `git@github.com:shllai/hop.git` and excludes `sahil87`
- [x] A-012 R4: `TestSkillEmbedMatchesCanonical` passes, confirming `src/cmd/hop/skill.md` matches `docs/site/skill.md` byte-for-byte
- [x] A-013 R5: `just test` (`cd src && go test ./...`) exits 0 across all packages

### Code Quality

- [x] A-014 Pattern consistency: Edits follow existing naming, constant, and test-assertion patterns of surrounding code (`fab/project/code-quality.md` § Principles)
- [x] A-015 No unnecessary duplication: Shared constants (`wtMissingHint`) and sync script (`./scripts/sync-skill.sh`) are reused rather than duplicated (`fab/project/code-quality.md` § Anti-Patterns)
- [x] A-016 Test strategy: Tests are updated alongside implementation edits (`fab/project/code-quality.md` § Test Strategy: `test-alongside`)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Use `"hop: wt is not installed. Install it: shll install wt (or https://shll.ai/install)"` for `wtMissingHint` | Directly specified in intake § 1 and O1 Brief #1; preserves `hop: <tool> is not installed. Install it: ...` format | S:90 R:95 A:90 D:85 |
| 2 | Certain | Use `"Update manually, or install via shll (https://shll.ai/install)."` for dev-build `hop update` hint and retain `brewFormula = "sahil87/tap/hop"` | Directly specified in intake § 2 and O1 Brief #2 | S:95 R:95 A:95 D:95 |
| 3 | Certain | Preserve legacy `/Cellar/` Homebrew fallback prose in `README.md:85` and `docs/site/install.md:122` | Accurately describes runtime `/Cellar/` fallback behavior, not deprecated new-install guidance | S:90 R:95 A:95 D:95 |

3 assumptions (3 certain, 0 confident, 0 tentative).
