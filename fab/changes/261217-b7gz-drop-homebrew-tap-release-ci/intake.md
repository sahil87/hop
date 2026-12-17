# Intake: Drop Homebrew Tap Update from Release CI

**Change**: 261217-b7gz-drop-homebrew-tap-release-ci
**Created**: 2026-12-17

## Origin

> Execute step T6 (Remove Update Homebrew tap from .github/workflows/release.yml and delete .github/formula-template.rb) of the plan at /home/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-17-shll-ai-plumbing-and-tap-retirement.md. Read the whole plan first (Decisions and Rules bind you), then implement only the T6 Brief for hop.

One-shot invocation executing Wave 2, Step **T6** of the multi-repo rollout plan `26-12-17-shll-ai-plumbing-and-tap-retirement.md` (Consolidate Ecosystem Plumbing into `shll` (`shll.ai`) & Retire Homebrew Tap CI).

Binding decisions from the plan (do not reopen):
- **Homebrew tap CI retirement**: Remove `Update Homebrew tap` and `.github/formula-template.rb` across all 8 tool repos (`shll`, `hexokit`, `fab-kit`, `gig`, `wt`, `idea`, `tu`, `hop`). Keep `sahil87/homebrew-tap` frozen as a read-only migration bridge at `shll 0.3.12` + `hexokit 3.44.0`.
- **Ecosystem plumbing**: `sahil87/shll` now owns `https://shll.ai/{install,link,versions.json}` via GitHub Pages, generating `versions.json` directly from the GitHub Releases API every 2 hours. `shll v0.3.10+` installs and upgrades directly from GitHub Release tarballs + `checksums.txt`.
- **Scope is strictly T6 (`hop` repo only)**: Remove the `Update Homebrew tap` step from `.github/workflows/release.yml`, delete `.github/formula-template.rb`, update stale release comments/constitution/memory referencing automatic tap pushes, and verify tests pass. Revoking `HOMEBREW_TAP_TOKEN` in GitHub repository settings is manual post-Wave-2 maintainer housekeeping.

## Why

1. **Homebrew tap pushes are now dead weight:** `shll v0.3.10+` installs and upgrades `hop` directly from GitHub Releases (`dist/hop-{os}-{arch}.tar.gz` verified against `dist/checksums.txt`, already published by `.github/workflows/release.yml`), and `sahil87/homebrew-tap` is frozen at `shll 0.3.12` + `hexokit 3.44.0` as a permanent migration stepping stone for legacy Homebrew users.
2. **Eliminate CI fragility and PAT sprawl:** Continuing to run `Update Homebrew tap` on every `v*` tag requires maintaining a `HOMEBREW_TAP_TOKEN` cross-repo PAT secret on `sahil87/hop` and fails the release job whenever that PAT expires or tap pushes conflict — for zero user value.
3. **Keep release scripts, constitution, and memory truthful:** `scripts/release.sh`, `justfile`, `fab/project/constitution.md` (Principle V), and `docs/memory/build/{release-pipeline,local}.md` still state that tagging a release updates `homebrew-tap`; leaving those behind creates immediate drift and violates Constitution Principle V.

## What Changes

### 1. `.github/workflows/release.yml` — Remove `Update Homebrew tap` step and unused `version` output

Remove the final `Update Homebrew tap` step (which authenticated with `secrets.HOMEBREW_TAP_TOKEN`, computed four SHA256 hashes, cloned `sahil87/homebrew-tap`, `sed`-substituted `.github/formula-template.rb` into `Formula/hop.rb`, and pushed to the tap).

Also remove the now-unused `version` output line from the `Extract version from tag` step (`steps.version.outputs.version` was consumed only by `Update Homebrew tap`; `Cross-compile`, `Determine release notes base tag`, and `Create GitHub Release` all consume `steps.version.outputs.tag`):

```yaml
      - name: Extract version from tag
        id: version
        run: |
          if [ "${{ github.event_name }}" = "workflow_dispatch" ]; then
            tag="${{ steps.create_tag.outputs.tag }}"
          else
            tag="${GITHUB_REF#refs/tags/}"
          fi
          echo "tag=$tag" >> "$GITHUB_OUTPUT"
```

Preserve all other workflow elements unchanged:
- Triggers (`push.tags: ["v*"]` and `workflow_dispatch` with `bump: patch|minor|major`), `permissions: contents: write`, `concurrency: release`.
- All pinned action SHAs (`actions/checkout`, `actions/setup-go`, `softprops/action-gh-release`).
- `Create tag (manual dispatch)`, `Cross-compile` (4 darwin/linux targets + `dist/checksums.txt`), `Determine release notes base tag`, and `Create GitHub Release` (now the final step of the job, uploading `dist/*.tar.gz` and `dist/checksums.txt`).

### 2. Delete `.github/formula-template.rb`

Delete `.github/formula-template.rb`.

Repo-wide search confirms `hop` has no Go tests (e.g., no `formula_test.go`), no `justfile` formula recipes, and no helper scripts referencing `.github/formula-template.rb` or `HOMEBREW_TAP_TOKEN` (unlike `fab-kit`, `gig`, or `tu`).

### 3. `scripts/release.sh` and `justfile` — Remove stale Homebrew tap-push copy

Update user-facing comments and post-push confirmation output that still claim CI updates the Homebrew tap:

- **`scripts/release.sh`**:
  - Header comment:
    ```bash
    # CI takes over from the tag push to cross-compile, package, and create
    # the GitHub Release.
    ```
  - Final output line:
    ```bash
    echo "Done — $new_tag pushed. CI will cross-compile and create the GitHub Release."
    ```
- **`justfile`**:
  - Comment above the `release` recipe:
    ```just
    # Cut a release: compute next semver tag from `git describe`, push the tag.
    # CI (.github/workflows/release.yml) takes over from there to cross-compile
    # and create the GitHub Release. Working tree must be clean.
    ```

### 4. `fab/project/constitution.md` — Align Principle V with retired tap CI

Principle V currently mandates:
> Releases SHALL be cut by tagging `v*`, with a GitHub Actions workflow that builds cross-platform binaries, publishes a GitHub Release, and updates `homebrew-tap`.

Update that sentence to:
> Releases SHALL be cut by tagging `v*`, with a GitHub Actions workflow that builds cross-platform binaries and publishes a GitHub Release.

Update the Governance line to `**Version**: 1.5.0 | **Ratified**: 2026-05-03 | **Last Amended**: 2026-12-17`.

### 5. Explicitly out of scope (preserve as-is)

- **`src/` Go implementation**: `hop update` (`src/internal/update/update.go`) keeps its standalone `/Cellar/` Homebrew fallback for hosts without `shll`, and `wtMissingHint` in `src/cmd/hop/resolve.go` is unchanged.
- **`README.md` and `docs/site/install.md`**: Neither references automatic Homebrew tap pushes on release; leave unchanged (also avoids triggering Constitution § Toolkit Standards review on those files).
- **GitHub secret cleanup**: Deleting the unused `HOMEBREW_TAP_TOKEN` secret on `sahil87/hop` is manual post-Wave-2 maintainer housekeeping outside git (documented as a retirement note in `docs/memory/build/release-pipeline.md`, matching the existing `SHLLAI_TOKEN` note).
- **`docs/specs/build-and-release.md`**: Human-curated pre-implementation spec; untouched.

## Affected Memory

- `build/release-pipeline`: (modify) Remove the `Update Homebrew tap` step, `Formula template (.github/formula-template.rb)` section, `HOMEBREW_TAP_TOKEN` setup checklist/runbook items, and `version` output description; record `Create GitHub Release` as the final step of `release.yml`, update the description frontmatter, and add a retirement note for the unused `HOMEBREW_TAP_TOKEN` secret (matching the existing `SHLLAI_TOKEN` note).
- `build/local`: (modify) Remove stale `homebrew-tap` / `formula template` mentions in the two cross-reference sentences pointing to `build/release-pipeline`.

## Impact

- **CI / Release**: `.github/workflows/release.yml` (modified), `.github/formula-template.rb` (deleted).
- **Release tooling & project governance**: `scripts/release.sh`, `justfile`, `fab/project/constitution.md` (minor wording updates).
- **Source code (`src/`)**: None — zero Go files modified.
- **Verification**: Run `just test` (`cd src && go test ./...`) and `just build`; validate `.github/workflows/release.yml` YAML parses cleanly; grep repo to verify no active CI/script references to `formula-template.rb` or `HOMEBREW_TAP_TOKEN` remain.

## Open Questions

None — all design decisions are locked by the T6 brief and the parent plan `26-12-17-shll-ai-plumbing-and-tap-retirement.md`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Remove `Update Homebrew tap` from `.github/workflows/release.yml` and delete `.github/formula-template.rb`, leaving `Create GitHub Release` (with `dist/*.tar.gz` and `dist/checksums.txt`) as the final step | Explicitly mandated by plan `26-12-17-shll-ai-plumbing-and-tap-retirement.md` (Decisions Already Taken + T6 brief) | S:98 R:95 A:98 D:98 |
| 2 | Certain | Remove the unused `version=${tag#v}` output from `Extract version from tag` in `.github/workflows/release.yml` | Verified by inspecting all steps in `release.yml`: only `Update Homebrew tap` consumed `steps.version.outputs.version`; all remaining steps use `steps.version.outputs.tag` | S:80 R:95 A:95 D:85 |
| 3 | Certain | Update `scripts/release.sh`, `justfile`, and `fab/project/constitution.md` (Principle V) to remove claims that release CI updates `homebrew-tap` | Leaving Principle V requiring `updates homebrew-tap` would directly contradict the change and fail review; `scripts/release.sh` and `justfile` comments/echo are part of the same release surface | S:85 R:95 A:95 D:90 |
| 4 | Certain | Leave `src/`, `README.md`, and `docs/site/install.md` unchanged | T6 brief scopes updates to release CI, `.github/formula-template.rb`, and README/memory lines referencing automatic tap pushes; neither `README.md` nor `docs/site/install.md` references automatic tap pushes, and `src/internal/update` intentionally keeps its `/Cellar/` fallback | S:90 R:95 A:95 D:90 |
| 5 | Certain | Record `HOMEBREW_TAP_TOKEN` secret deletion as a manual post-Wave-2 housekeeping note in `docs/memory/build/release-pipeline.md` rather than executing it in CI/code | Plan explicitly designates secret deletion as post-Wave-2 maintainer housekeeping; matches the existing `SHLLAI_TOKEN` retirement note pattern in `docs/memory/build/release-pipeline.md` | S:95 R:98 A:98 D:95 |

5 assumptions (5 certain, 0 confident, 0 tentative, 0 unresolved).
