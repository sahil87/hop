# Plan: Drop Homebrew Tap Update from Release CI

**Change**: 261217-b7gz-drop-homebrew-tap-release-ci
**Intake**: `intake.md`

## Requirements

### Build: Release Pipeline & Governance

#### R1: Release workflow ends at GitHub Release without Homebrew tap push
`.github/workflows/release.yml` MUST NOT contain the `Update Homebrew tap` step, MUST NOT reference `HOMEBREW_TAP_TOKEN` or `.github/formula-template.rb`, and MUST NOT emit the unused `version=${tag#v}` output in `Extract version from tag`. All other workflow triggers (`push.tags: ["v*"]`, `workflow_dispatch`), permissions (`contents: write`), concurrency, SHA-pinned actions, `Create tag (manual dispatch)`, `Cross-compile` (4 targets + `dist/checksums.txt`), `Determine release notes base tag`, and `Create GitHub Release` (now the final step) SHALL remain intact.

- **GIVEN** `.github/workflows/release.yml` on a `v*` tag push or `workflow_dispatch` from `main`
- **WHEN** the `release` job executes
- **THEN** it cross-compiles all four darwin/linux binaries, writes `dist/checksums.txt`, and publishes `dist/*.tar.gz` and `dist/checksums.txt` via `Create GitHub Release` as the final step
- **AND** no step clones or pushes to `sahil87/homebrew-tap` or reads `HOMEBREW_TAP_TOKEN`

#### R2: Formula template deleted
`.github/formula-template.rb` MUST be deleted from the repository, and no active workflow, script, or test in the repository SHALL reference `.github/formula-template.rb` or `HOMEBREW_TAP_TOKEN`.

- **GIVEN** the repository working tree after applying this change
- **WHEN** inspecting `.github/` and searching workflows, scripts, `justfile`, and `src/`
- **THEN** `.github/formula-template.rb` does not exist
- **AND** zero references to `formula-template.rb` or `HOMEBREW_TAP_TOKEN` remain in CI workflows, scripts, `justfile`, or `src/`

#### R3: Release script, justfile, and Constitution Principle V updated
`scripts/release.sh`, `justfile`, and `fab/project/constitution.md` MUST NOT state that tagging a release automatically updates `homebrew-tap`:
- `scripts/release.sh` header comment and final `echo` line SHALL describe CI as cross-compiling and creating the GitHub Release only.
- `justfile` `release` recipe comment SHALL describe CI as cross-compiling and creating the GitHub Release only.
- `fab/project/constitution.md` Principle V SHALL state that releases publish a GitHub Release (without `and updates homebrew-tap`), and Governance SHALL be updated to `**Version**: 1.5.0 | **Ratified**: 2026-05-03 | **Last Amended**: 2026-12-17`.

- **GIVEN** a maintainer reading `scripts/release.sh`, `justfile`, or `fab/project/constitution.md`
- **WHEN** checking what happens on `just release` / pushing a `v*` tag
- **THEN** all three files accurately state that CI builds cross-platform binaries and publishes a GitHub Release without updating `homebrew-tap`

#### R4: Workflow syntax, build, and Go tests remain valid
`.github/workflows/release.yml` MUST parse as valid YAML, `just test` (`cd src && go test ./...`) MUST pass, and `just build` MUST succeed with zero regressions.

- **GIVEN** the modified repository
- **WHEN** parsing `.github/workflows/release.yml` as YAML and running `just test` and `just build`
- **THEN** YAML parsing exits 0, all Go tests pass, and `./bin/hop` builds cleanly

### Non-Goals

- Modifying `src/` Go code — `src/internal/update/update.go` retains its standalone `/Cellar/` Homebrew fallback and `src/cmd/hop/resolve.go` retains `wtMissingHint`.
- Editing `README.md` or `docs/site/install.md` — neither references automatic release tap pushes, and keeping them untouched avoids unnecessary toolkit-standard churn.
- Deleting the `HOMEBREW_TAP_TOKEN` repository secret on GitHub — out-of-band post-Wave-2 maintainer action, recorded as a retirement note in `docs/memory/build/release-pipeline.md`.
- Editing `docs/specs/build-and-release.md` — human-curated pre-implementation spec.

### Design Decisions

#### Retire automated Homebrew tap pushes in release CI
**Decision**: Remove `Update Homebrew tap` from `.github/workflows/release.yml` and delete `.github/formula-template.rb`, ending the release workflow at `Create GitHub Release` (which publishes `dist/*.tar.gz` and `dist/checksums.txt`).
**Why**: `shll v0.3.10+` installs and upgrades directly from GitHub Release tarballs verified against `checksums.txt`, and `sahil87/homebrew-tap` is frozen at `shll 0.3.12` + `hexokit 3.44.0` as a read-only migration bridge. Keeping automated tap pushes adds CI fragility and requires maintaining a cross-repo `HOMEBREW_TAP_TOKEN` PAT for zero value.
**Rejected**: Keeping `Update Homebrew tap` gated or optional in `release.yml` — leaves dead CI code, `.github/formula-template.rb`, and PAT maintenance overhead across 8 repos for a frozen tap.
*Introduced by*: 261217-b7gz-drop-homebrew-tap-release-ci

### Deprecated Requirements

#### Automated Homebrew tap push on release
**Reason**: Superseded by direct GitHub Release tarball + `checksums.txt` distribution via `shll` (`https://shll.ai/versions.json` generated directly from GitHub Releases API); `sahil87/homebrew-tap` is frozen as a migration bridge.
**Migration**: Users install and update via `shll` (`curl -fsSL https://shll.ai/install | sh -s -- hop` / `hop update` → `shll update hop`).

## Tasks

### Phase 2: Core Implementation

- [x] T001 Update `.github/workflows/release.yml` to remove the `Update Homebrew tap` step and the unused `version=${tag#v}` output in `Extract version from tag` <!-- R1 -->
- [x] T002 [P] Delete `.github/formula-template.rb` <!-- R2 -->
- [x] T003 [P] Update stale Homebrew tap-push copy in `scripts/release.sh`, `justfile`, and `fab/project/constitution.md` (Principle V and Governance `1.5.0` / `2026-12-17`) <!-- R3 -->

### Phase 3: Integration & Edge Cases

- [x] T004 Validate `.github/workflows/release.yml` YAML syntax, verify zero active references to `formula-template.rb` or `HOMEBREW_TAP_TOKEN`, and run `just test` and `just build` <!-- R4 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `.github/workflows/release.yml` ends at `Create GitHub Release` (uploading `dist/*.tar.gz` and `dist/checksums.txt`), with triggers, permissions, concurrency, SHA-pinned actions, `Create tag (manual dispatch)`, `Cross-compile`, and `Determine release notes base tag` preserved intact
- [x] A-002 R2: `.github/formula-template.rb` is deleted from the repository
- [x] A-003 R3: `scripts/release.sh`, `justfile`, and `fab/project/constitution.md` (Principle V + Governance `1.5.0` / `2026-12-17`) no longer claim that release CI updates `homebrew-tap`

### Removal Verification

- [x] A-004 R1: `.github/workflows/release.yml` has no `Update Homebrew tap` step, no `HOMEBREW_TAP_TOKEN` reference, no `.github/formula-template.rb` reference, and no unused `version=${tag#v}` output in `Extract version from tag`
- [x] A-005 R2: Zero references to `formula-template.rb` or `HOMEBREW_TAP_TOKEN` remain across `.github/`, `scripts/`, `justfile`, and `src/`

### Scenario Coverage

- [x] A-006 R4: `.github/workflows/release.yml` parses cleanly as valid YAML
- [x] A-007 R4: `just test` (`cd src && go test ./...`) passes and `just build` succeeds with zero errors

### Code Quality

- [x] A-008 Pattern consistency: Modified workflow, script, justfile, and constitution edits match existing formatting, comments, and conventions without unrelated changes
- [x] A-009 Readability and maintainability: `scripts/release.sh` and `justfile` remain concise and thin per Constitution Principle V (no dead lines or stale comments)

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Bump `fab/project/constitution.md` Governance version from `1.4.0` to `1.5.0` (`2026-12-17`) when updating Principle V | Principle V is a core principle amendment (removing a SHALL clause), matching the minor-version increment convention used on prior principle updates (`1.3.0` → `1.4.0`) | S:85 R:95 A:90 D:85 |
| 2 | Certain | Keep `Extract version from tag` step outputting only `tag=$tag` (dropping `version=${tag#v}`) | Every remaining step in `.github/workflows/release.yml` consumes `steps.version.outputs.tag`; `version` had `Update Homebrew tap` as its sole consumer | S:85 R:95 A:95 D:90 |

2 assumptions (2 certain, 0 confident, 0 tentative).
