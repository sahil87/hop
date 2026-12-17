---
description: "tag-driven GitHub Actions release workflow; cross-compile matrix + checksums.txt; GitHub Release publication; shll.ai help-reference pull model; scripts/release.sh"
type: memory
---
# Release Pipeline

How `hop` cuts a release. Hand-rolled GitHub Actions workflow mirroring `~/code/sahil87/run-kit`'s shape, with a tag-driven version source (no `VERSION` file — `hop` is single-binary, so the git tag itself is the source of truth).

## Trigger

A release is triggered by pushing a tag matching `v*` to the origin remote. In practice this happens via:

```
just release [patch|minor|major]   # default: patch
```

which delegates to `scripts/release.sh`. That script computes the next tag, creates it locally, and pushes it. The push fires `.github/workflows/release.yml`, and CI takes over.

The workflow also accepts a `workflow_dispatch` trigger (inputs: `bump` = `patch`/`minor`/`major`, default `patch`) so a release can be cut from the GitHub Actions UI without a local checkout — on that path the **Create tag (manual dispatch)** step computes and pushes the tag inside CI (see Workflow steps below). A `workflow_dispatch` run must originate from `main` (the job's `if` guard). There is no branch-push trigger and no schedule.

## `scripts/release.sh`

Computes the next semver tag from the current latest tag and pushes it. It does **not** modify any tracked files (no `VERSION` file write, no commit step) — this is a deliberate divergence from run-kit, which uses a `VERSION` file because it's a multi-binary monorepo.

Behavior:

- Accepts exactly one of `patch | minor | major` (or `-h`/`--help`). Multiple bump types or unknown values exit 1 with a usage message. Bare invocation prints usage and exits 0.
- Pre-flight: rejects dirty working tree (`git status --porcelain` non-empty) and detached HEAD. Both exit 1.
- Computes current tag via `git describe --tags --abbrev=0 2>/dev/null || echo "v0.0.0"`. The `v0.0.0` fallback handles the first-release case (no tags yet) — `release.sh patch` produces `v0.0.1`, `minor` produces `v0.1.0`, `major` produces `v1.0.0`.
- Bump arithmetic:

  ```sh
  case "$bump_type" in
    patch) patch=$((patch + 1)) ;;
    minor) minor=$((minor + 1)); patch=0 ;;
    major) major=$((major + 1)); minor=0; patch=0 ;;
  esac
  ```

- Creates the tag with `git tag "$new_tag"` and pushes with `git push origin "$new_tag"`.
- No `--force` flag, no main-branch check — releases can happen from any branch (mirrors run-kit; intentional flexibility for hotfix flows).

## Workflow steps (`.github/workflows/release.yml`)

Single job (`release`) on `ubuntu-latest`, `permissions: contents: write` (no extra repository secrets beyond the default `GITHUB_TOKEN`). The job has seven named steps, with **Create tag (manual dispatch)** gated by `if: github.event_name == 'workflow_dispatch'` — the ordinary tag-push path executes six steps:

1. **Checkout** with `fetch-depth: 0` — needed for the previous-tag-base computation. Checks out `main` on a `workflow_dispatch` run, otherwise `github.ref`.
2. **Create tag (manual dispatch)** *(`workflow_dispatch` only)* — gated by `if: github.event_name == 'workflow_dispatch'`. Configures the `github-actions[bot]` identity, runs `scripts/release.sh "${{ inputs.bump }}"` to compute + push the next tag, and exports the new tag via `$GITHUB_OUTPUT`. On the tag-push path this step is skipped entirely (the tag already exists).
3. **Setup Go** with `go-version-file: src/go.mod` — keeps the CI Go version in lockstep with `go.mod`.
4. **Extract version from tag** — sets the `tag` output (with `v` prefix, e.g. `v0.0.1`) used for ldflags injection, base-tag calculation, and release creation. On a `workflow_dispatch` run the tag comes from the `Create tag` step's output; otherwise from `${GITHUB_REF#refs/tags/}`.
5. **Cross-compile** — loops over `darwin/arm64 darwin/amd64 linux/arm64 linux/amd64`, building with `CGO_ENABLED=0` and `-ldflags "-X main.version=${tag}"`. Each binary is tarred via `tar -czf "../dist/${output}.tar.gz" -C "../dist/${output}" hop` — archives contain only the `hop` binary (no LICENSE/README inside). After the loop finishes, generates `dist/checksums.txt` via `(cd ../dist && LC_ALL=C sha256sum hop-*.tar.gz > checksums.txt)` for fail-closed SHA256 verification by `shll`'s direct installer.
6. **Determine release notes base tag** — minor-aware logic: if the patch component is `0` (minor bump), `base_tag` is set to the earliest tag matching `v{major}.{minor-1}.*` (sorted by `version:refname`, head -1), so v0.2.0's notes span the entire 0.1.x series. For patch bumps and major bumps, `base_tag` is left unset (default behavior: compare against the immediate previous tag).
7. **Create GitHub Release** via `softprops/action-gh-release` with `files:` uploading both `dist/*.tar.gz` and `dist/checksums.txt`, `generate_release_notes: true`, and `previous_tag: ${{ steps.release-base.outputs.base_tag }}`. This is the final step of the job.

## Action SHAs

All third-party actions are pinned to commit SHAs with `# v<N>` comments:

| Action | SHA | Tag |
|---|---|---|
| `actions/checkout` | `34e114876b0b11c390a56381ad16ebd13914f8d5` | v4 |
| `actions/setup-go` | `40f1582b2485089dde7abd97c1529aa768e1baff` | v5 |
| `softprops/action-gh-release` | `153bb8e04406b158c6c84fc1615b65b24149a1fe` | v2 |

**Policy**: SHAs match `~/code/sahil87/run-kit/.github/workflows/release.yml` at apply time. Deviations need explicit justification — the lockstep keeps both repos updateable via a single-source diff if a third-party action ever needs bumping.

## Help reference (shll.ai)

shll.ai renders an expandable "Command reference" on each tool's landing page from a per-tool `help/<tool>.json` artifact. hop's slice of that artifact is produced by the hidden [`hop help-dump`](/cli/subcommands.md#hop-help-dump--json-help-tree-contract) command, which remains the **contract surface**.

**Transport inversion (2026-06-03)** — shll.ai's help collection used to be **push**-based: hop's release workflow ran a final `Dump help tree and PR to shll.ai` step (added by change `jr5f`) that dumped the help tree from the freshly built binary, injected `captured_at`, validated the envelope, and opened an auto-merged PR into `sahil87/shll.ai`. On 2026-06-03 shll.ai inverted the transport to **pull**: shll.ai's own scheduled job installs each tool and runs the published binary's `hop help-dump` itself to collect `help/hop.json`. With that puller confirmed live, change `g56l` tore down hop's push wiring — the `Dump help tree and PR to shll.ai` workflow step, the `help-dump` justfile recipe, and `scripts/help-dump.sh` were all removed. **hop no longer pushes**; it only exposes the `hop help-dump` command for shll.ai to pull.

> The `SHLLAI_TOKEN` repository secret (the push step's `contents:write` + `pull-requests:write` PAT on `sahil87/shll.ai`) became unused with the push step gone. Deleting it from `sahil87/hop` is a manual maintainer follow-up (GitHub UI) the teardown change could not perform — retire it once no other usage is confirmed.

## Release-day runbook

1. `just release [patch|minor|major]` (default `patch`) on a clean working tree, on a branch (or run the `Release` workflow via `workflow_dispatch` on `main`).
2. Watch the workflow at `https://github.com/sahil87/hop/actions`.
3. Verify the GitHub Release page shows all four `hop-{os}-{arch}.tar.gz` assets and `checksums.txt`.

Distribution flows directly from GitHub Releases: `shll` downloads the platform tarball, verifies its SHA256 against `checksums.txt` (or GitHub Release digest metadata), and discovers new versions via `https://shll.ai/versions.json` (generated from the GitHub Releases API). `sahil87/homebrew-tap` is frozen as a read-only migration bridge and receives no automated release pushes.

## Out of scope

These are policy decisions, not deferrals:

- **Code signing / notarization** — binaries ship unsigned. macOS users see a Gatekeeper warning on first run for direct downloads; brew installs typically don't trip it as hard. An Apple Developer account ($99/yr) is not justified for personal-tooling CLIs.
- **Linux native packaging** (`.deb`, `.rpm`, custom apt/dnf repos) — Linux users install via brew-on-Linux or direct tar.gz download.
- **Prerelease tags** (`v0.0.1-rc.1`) — `release.sh` accepts only `patch|minor|major`. Adding RC support is ~30 LOC across the script and the workflow if/when iterative pipeline testing becomes valuable.
- **A `VERSION` file** — git tag is the single source of truth (single-binary project; run-kit's multi-binary `VERSION`-file rationale doesn't apply).
- **Goreleaser** — the minor-aware base-tag logic for release notes is awkward in goreleaser (requires disabling its changelog and using post-hoc `gh release edit`); cleaner here via `softprops/action-gh-release`'s `previous_tag` parameter. Switching back is a one-evening rewrite if the project grows multiple binaries or wants signing/Docker/Snap.

## Design Decisions

### Retire automated Homebrew tap pushes in release CI
**Decision**: End `.github/workflows/release.yml` at `Create GitHub Release` (uploading `dist/*.tar.gz` and `dist/checksums.txt`) with no Homebrew formula template or tap push step.
**Why**: `shll` installs and upgrades directly from GitHub Release tarballs verified against `checksums.txt`, while `sahil87/homebrew-tap` stays frozen as a read-only migration bridge. Eliminating tap pushes removes cross-repo PAT management (`HOMEBREW_TAP_TOKEN`) and release-CI failure modes.
**Rejected**: Keeping an optional or gated `Update Homebrew tap` step — retains dead workflow code, a formula template, and secret maintenance across the toolkit for a frozen tap.
*Introduced by*: 261217-b7gz-drop-homebrew-tap-release-ci

### Runtime-probed optional toolkit dependencies
**Decision**: `hop` treats sibling toolkit tools such as `wt` as runtime-probed optional dependencies rather than package-level dependencies; when `wt` is absent, `wt`-delegating surfaces fail fast with an install hint (`wtMissingHint`).
**Why**: Each tool in the shll toolkit installs and versions independently — users who never touch worktree features do not pay the `wt` install cost, and tools release on separate cadences.
**Rejected**: Coupling tools via package-manager dependencies, which forces every `hop` user to install `wt`.
*Introduced by*: 260720-anwl-remove-wt-brew-dependency

## Cross-references

- `docs/specs/build-and-release.md` — pre-implementation design intent and behavioral scenarios.
- `docs/memory/build/local.md` — `just build` / `just install` for local development.
- `docs/memory/build/ci-pipeline.md` — the push/PR test gate (`ci.yml`); shares this workflow's SHA-pinned actions and `src/`-rooted Go setup, but fires on pushes/PRs (not `v*` tags) and only needs `contents: read`.
- `docs/memory/cli/subcommands.md` — the binary being released, including its `--version` surface and the hidden [`hop help-dump`](/cli/subcommands.md#hop-help-dump--json-help-tree-contract) producer that shll.ai's scheduled job pulls (see Help reference above).
