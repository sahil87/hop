# Intake: Write Through Symlinked Config

**Change**: 261205-kvqm-write-through-symlinked-config
**Created**: 2026-12-05

## Origin

Dispatched by `/fab-proceed` (promptless create-intake) from a conversational session. The synthesized description from that conversation:

> **Problem.** `hop` destroys a symlinked config on every config write. When `~/.config/hop/hop.yaml` is a symlink (e.g. to a GNU-stow / dotfiles-managed copy), any config-mutating command replaces the symlink itself with a regular file, so the dotfiles copy silently stops being what hop reads and machines drift apart. Observed in the wild: on two of the user's machines the file had become a plain file; one copy had been rewritten with 4-space indentation and contained a repo the dotfiles copy lacked.
>
> **Decided fix.** Resolve symlinks at the top of `atomicWrite`, so the temp file and the rename happen beside the real file.

Interaction mode: conversational, then one-shot dispatch. The root cause was verified in the conversation by reading the code and by a reproduction (throwaway `$HOME`, `hop.yaml` symlinked to a separate "dotfiles" file; after `hop rm hop --yes`, `ls -l` showed `hop.yaml` as a regular file carrying the change while the dotfiles target was untouched; `hop rm` without `--yes` only prints a consent message and writes nothing). The fix shape, the rejected alternatives, and the out-of-scope items below were all agreed in that conversation. File/line references were re-verified against the code at intake time (see Impact § Verification notes).

## Why

**The pain.** Every hop config write funnels through `atomicWrite` in `src/internal/yamled/yamled.go` (function at line 332). It creates a temp file in `filepath.Dir(path)` and then calls `os.Rename(tmpPath, path)` (line 373). `rename(2)` onto a symlink replaces the **link itself**, not its target. So when `~/.config/hop/hop.yaml` is a symlink into a dotfiles repo:

1. The first `hop add`, `hop add -r`, `hop add -g`, `hop clone <url>`, or `hop rm --yes` replaces the symlink with a plain regular file holding the new content.
2. The dotfiles copy is left untouched — it stops being what hop reads, with no warning.
3. Each machine's `hop.yaml` then drifts independently. Observed: two machines had plain files; one had been re-indented to 4 spaces and contained a repo the dotfiles copy lacked.

**Why this is hop's bug, not misconfiguration.** hop itself recommends exactly this setup. `hop config init` prints (`src/cmd/hop/config.go:50`):

```
Tip: to sync this config across machines, keep it in your dotfiles and symlink ~/.config/hop/hop.yaml to it.
```

The same tip appears as a comment at the top of the embedded starter content (`src/internal/config/starter.yaml` line 2–3) and is documented in `docs/memory/config/init-bootstrap.md` and `docs/memory/config/search-order.md` (Design Decision 1: "Dotfile sync still works — symlink `~/.config/hop/hop.yaml` to a tracked file"). Since the config lives at a single fixed path with no env-var override, a symlink is the *only* sync mechanism hop offers — and every write silently breaks it.

**If we don't fix it.** Every user who follows hop's own tip loses sync on their first write, silently. Config drift across machines is invisible until a repo is "missing" on one machine.

**Why this approach.** Resolving the symlink before the temp-file/rename keeps the atomic-write guarantee the specs promise (temp + rename on one filesystem) while writing to the real file. Alternatives rejected:

- **Tell users to symlink the whole `~/.config/hop` directory instead** (stow "folding"). It works — the rename then happens inside the linked directory — but it is a workaround in the user's dotfiles tooling, does nothing for other users following hop's own tip (which says to symlink the *file*), and is unnecessary once hop is fixed.
- **Non-atomic in-place truncate-and-write through the link** (`os.WriteFile` on the link path). Not chosen: it gives up the atomic-write guarantee the specs promise (a crash mid-write could leave a truncated `hop.yaml`).

## What Changes

### 1. `atomicWrite` resolves symlinks first (`src/internal/yamled/yamled.go`)

Add symlink resolution at the very top of `atomicWrite`, before `dir` is computed, so the temp file is created in the **target's** directory and the rename replaces the **target**:

```go
func atomicWrite(path string, data []byte) error {
	// Write through symlinks: rename(2) onto a link replaces the link itself,
	// which would detach a dotfiles-managed hop.yaml from its target.
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	dir := filepath.Dir(path)
	...
```

The rest of the function is unchanged. Exact behavior:

- **Resolution**: `filepath.EvalSymlinks` resolves the full chain (link → link → file) and any symlinked parent directories. The returned path is the real file.
- **Fallback**: if `EvalSymlinks` fails (e.g. the path does not exist, or a dangling link), fall through to today's behavior using the original `path` unchanged. In practice all four yamled write callers `os.ReadFile(path)` before writing, so the file exists and resolution succeeds; the fallback is defensive.
- **Atomicity preserved**: `os.CreateTemp(dir, filepath.Base(path)+".tmp.*")` now runs in the target's directory, so the rename stays within one filesystem and remains atomic. Accepted consequence: a `hop.yaml.tmp.*` file briefly appears in the dotfiles / stow directory during the write (and the temp-file prefix uses the *target's* basename — if the dotfiles file is named differently, e.g. `hop-config.yaml`, the temp is `hop-config.yaml.tmp.*`).
- **Mode preservation**: the existing `os.Stat(path)` + `os.Chmod(tmpPath, mode)` logic keeps working and now stats the resolved target. (Note: `os.Stat` already follows symlinks, so the captured mode was already the target's mode; the change makes the stat and the rename refer to the same file explicitly.) The target's mode MUST survive the write.
- **Unwritable target directory**: if the target's directory is not writable, `os.CreateTemp` fails and `atomicWrite` returns its existing error (`yamled: create temp in <target-dir>: ...`). The symlink and the target are both left untouched — the write fails rather than breaking the link. No fallback to writing beside the link.
- **Error messages** naturally name the resolved path/dir (e.g. `yamled: rename <tmp> → /home/u/dotfiles/hop.yaml: ...`). No change to message formats.
- **Doc comment**: update the `atomicWrite` doc comment (lines 327–331) to state that it writes through symlinks (temp file beside the resolved target, rename replaces the target, link preserved).

No changes to `AppendURL`, `RemoveURL`, `EnsureGroup`, `MergeScan`, `RenderScan`, or `WouldRemoveURL` — they all call `atomicWrite` (or don't write at all) and inherit the fix.

### 2. Tests (`src/internal/yamled/yamled_test.go`)

Test strategy is **test-alongside** (`fab/project/code-quality.md`). Add a symlinked-config case modelled on the existing `TestAppendURLPreservesFileMode` (line 217) and `TestMergeScanPreservesFileMode` (line 466). Shape:

```go
// TestAppendURLWritesThroughSymlink verifies that when hop.yaml is a symlink
// (e.g. to a dotfiles-managed copy), the write replaces the link's target and
// leaves the link in place.
func TestAppendURLWritesThroughSymlink(t *testing.T) {
	root := t.TempDir()
	dotfiles := filepath.Join(root, "dotfiles")
	cfgDir := filepath.Join(root, "config", "hop")
	// mkdir both; write target at dotfiles/hop.yaml with mode 0640 (non-default,
	// so preservation is observable) containing a `default` flat group.
	// os.Symlink(target, cfgDir/hop.yaml)
	// AppendURL(cfgDir/hop.yaml, "default", "git@github.com:foo/b.git")
	// Assert:
	//   - os.Lstat(link).Mode()&os.ModeSymlink != 0   (still a symlink)
	//   - os.Readlink(link) == original target          (link unchanged)
	//   - target content contains both a.git and b.git
	//   - os.Stat(target).Mode().Perm() == 0o640       (mode preserved)
	//   - no leftover *.tmp.* files in dotfiles/ or cfgDir/
}
```

Assertions required by the agreed description: after a write through a symlinked path, (a) the path is still a symlink, (b) the target has the new content, (c) the target's mode is preserved. The `Readlink`-unchanged and no-leftover-temp-files assertions are cheap additions consistent with existing tests' cleanup expectations.

Coverage beyond `AppendURL`: since all writers share `atomicWrite`, one `AppendURL` case proves the mechanism; adding a `RemoveURL` (backs `hop rm`, the reproduced path) case is a reasonable second test. An unwritable-target-directory case (target dir `chmod 0555`, skip when `os.Getuid() == 0`, mirroring `TestAppendURLLeavesOriginalOnTempCreateFail` at line 178) asserting an error is returned and both the link and target are unchanged would cover the "fail rather than break the link" requirement.

Constitution "Test Integrity" applies: tests conform to the spec wording updated in § 3.

### 3. Spec wording (`docs/specs/`)

The "temp file + rename in the same directory" wording should say the write resolves symlinks and replaces the link's target. Verified locations:

- `docs/specs/config-resolution.md` line 285 (`- Marshals and atomically writes back via temp file + \`os.Rename\` in the same directory.`) — **needs change**: e.g. "…via temp file + `os.Rename` in the same directory as the resolved file. A symlinked `hop.yaml` is written through: the link's target is replaced and the link itself is preserved." Line 293 (Given/When/Then `**AND** the write is atomic (temp file + rename in same dir)`) — **optional** small tweak; consider adding a scenario:

  > **GIVEN** `~/.config/hop/hop.yaml` is a symlink to `~/dotfiles/hop.yaml`
  > **WHEN** a config-mutating command (`hop clone <url>`, `hop add`, `hop rm --yes`) writes the config
  > **THEN** `~/dotfiles/hop.yaml` holds the new content
  > **AND** `~/.config/hop/hop.yaml` is still a symlink to it

- `docs/specs/architecture.md` line 157 (`AppendURL` row: "…atomically writes via temp file + `os.Rename` in the same directory.") — **needs change** (same wording). Line 255 (Design Decision 4: "`internal/yamled.AppendURL` writes to a temp file in the same directory and `os.Rename`s into place") — **needs change** (add: resolves symlinks first so a symlinked config keeps its link). Line 210 (wrapper table: "atomic temp+rename") — **no change needed** (still accurate at that altitude).
- `docs/specs/cli-surface.md` line 251 (`The YAML write is **comment-preserving and atomic** (temp file + rename via \`internal/yamled\`)`) — **no change strictly needed** (still accurate; it links to architecture.md which carries the detail). Optional: append "; writes through a symlinked `hop.yaml`".

### 4. No CLI surface changes

- No new flags, env vars, or subcommands (Constitution III, VI).
- The `wrote: <path>` status line (`src/cmd/hop/config_add.go:358/369/397`, `src/cmd/hop/config_rm.go:292`) keeps printing the unresolved `configPath` (`~/.config/hop/hop.yaml`), not the resolved target. Same for `created:` and error prefixes produced in the cmd layer.
- Help text, README, and `docs/site/` are untouched, so no toolkit-standards check is triggered.

### Explicitly out of scope

- **`WriteStarter` and `EnsureSkeleton`** (`src/internal/config/config.go` lines 267 / 308) use `os.WriteFile`, which already follows symlinks — no change.
- **Indentation**: yaml.v3 re-indents to 4 spaces on round-trip (documented contract in the `yamled` package doc: "comment preservation is the contract, byte-perfect formatting is not"; covered by `TestAppendURLNonDefaultIndentRoundTrips`). After this fix the first hop write will re-indent a 2-space dotfiles copy once, giving one noisy diff in the dotfiles repo. Pinning the encoder indent was raised as a *separate* decision and is NOT part of this change.
- **Detecting/repairing already-broken setups** (machines where the link was already replaced by a regular file): not in scope; users re-link manually.
- Stale spec content unrelated to this fix (e.g. `hop config scan` references in `cli-surface.md`, `$HOP_CONFIG` in `config-resolution.md` Design Decision 6) — not touched.

## Affected Memory

- `architecture/wrapper-boundaries`: (modify) `internal/yamled` section — the "writes back via temp file + `os.Rename` (atomic on the same filesystem)" bullet gains: symlinks are resolved first (`filepath.EvalSymlinks`), temp file is created beside the resolved target, the rename replaces the target, the link is preserved; unwritable target dir fails the write. Also the Design Decision 5 "**Atomic file writes**" item (line 191).
- `architecture/package-layout`: (modify) `internal/yamled` description (line 124 "atomically writes back via temp file + rename") and, optionally, the tree comment at line 49 ("atomic write") — note write-through-symlink behavior.
- `config/add-register`: (modify) "Write / merge semantics" → "**Atomicity**" bullet (line 295) — add that a symlinked `hop.yaml` is written through (target replaced, link preserved).
- `config/init-bootstrap`: (modify) after the `Tip:` explanation (line 26), add a short note that the symlink setup is safe because all yamled writes resolve the link and replace its target (cross-link to `architecture/wrapper-boundaries`).

(Also mentions symlinks/atomic writes but needs no change: `config/search-order` Design Decision 1 — "Dotfile sync still works — symlink…" — now actually true; `cli/subcommands` line 106 "atomic temp+rename" — still accurate.)

## Impact

**Code**

- `src/internal/yamled/yamled.go` — `atomicWrite` (line 332): ~4 added lines + doc comment update. No signature change; unexported.
- `src/internal/yamled/yamled_test.go` — 1–3 new tests.

**Behavior** — every config-mutating path inherits the fix via `atomicWrite`. Verified writer set (all four yamled write functions call `atomicWrite`): `AppendURL` (line 58), `RemoveURL` (line 131), `EnsureGroup` (line 238), `MergeScan` (line 440). Commands reaching them:

| Command | yamled call(s) | Site |
|---|---|---|
| `hop clone <url>` | `AppendURL`; `EnsureGroup` (only after a fresh `EnsureSkeleton`) | `src/cmd/hop/clone.go:263`, `:138` |
| `hop add <dir>` / `hop add -r <dir>` | `MergeScan` | `src/cmd/hop/config_add.go:164` |
| `hop add -g <group>` | `EnsureGroup` + `MergeScan` | `src/cmd/hop/config_add.go:320`, `:164` |
| `hop rm <name> --yes` / picker `hop rm` | `RemoveURL` | `src/cmd/hop/config_rm.go:284` |
| hidden aliases `hop config add`, `hop config rm` | same shared `runAdd` / `removeRepo` | — |

Read-only paths (`RenderScan` for `hop add -p`, `WouldRemoveURL` for `hop rm --dry-run`, all `config.Load` readers) are unaffected.

**Cross-platform** — `filepath.EvalSymlinks` is portable across darwin/linux (both supported targets). On macOS, `t.TempDir()` lives under `/var/folders → /private/var/folders`; tests must compare link targets via `os.Readlink` against what was passed to `os.Symlink`, and compare file identity / content rather than raw resolved path strings.

**Dependencies** — none added (stdlib `path/filepath`, already imported).

**Verification notes** (description vs. code at intake time): `atomicWrite` at line 332 and `os.Rename` at line 373 — match. Writer set `AppendURL`/`RemoveURL`/`EnsureGroup`/`MergeScan` — matches exactly. Affected-command list in the description omitted `hop add -g` (via `EnsureGroup`) and the hidden aliases `hop config add` / `hop config rm`; they are covered by the same fix. The description's mode-preservation note ("should reflect the target file's mode") is already true today because `os.Stat` follows symlinks — the bug was only the rename. Spec line references (config-resolution 285/293, architecture 157/210/255, cli-surface 251) — match.

## Open Questions

- Should the symlink regression test also cover `RemoveURL` and the unwritable-target-directory failure path, or is a single `AppendURL` case sufficient? (Defaulted in Assumptions: one required, two recommended — plan decides.)
- Should `docs/specs/cli-surface.md` line 251 get the optional "writes through a symlinked `hop.yaml`" note, or rely on the architecture.md link? (Defaulted: optional.)

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Fix location is `yamled.atomicWrite`: add `filepath.EvalSymlinks(path)` at the top and reassign `path` on success | Discussed — agreed fix with verbatim code; verified `atomicWrite` (line 332) is the single choke point for all four writers | S:95 R:90 A:95 D:95 |
| 2 | Certain | On `EvalSymlinks` error, fall back to the original path (today's behavior) | Discussed — explicitly specified; callers read the file first so resolution normally succeeds | S:90 R:90 A:90 D:90 |
| 3 | Certain | Temp file is created in the resolved target's directory; a transient `*.tmp.*` file appearing in the dotfiles dir is accepted | Discussed — accepted consequence of keeping rename on one filesystem (atomicity) | S:90 R:85 A:90 D:90 |
| 4 | Certain | Unwritable target directory → write fails with the existing `create temp` error; link and target untouched, no fallback to writing beside the link | Discussed — "should fail with an error rather than break the link"; existing CreateTemp error path already does this | S:85 R:85 A:90 D:90 |
| 5 | Certain | Mode preservation keeps working and reflects the target's mode; existing `os.Stat` + `Chmod` logic unchanged | Discussed requirement; `os.Stat` already follows links, so no logic change needed | S:90 R:90 A:95 D:95 |
| 6 | Certain | Rejected: symlink-the-directory workaround and non-atomic in-place write through the link | Discussed — directory symlink is a user-side workaround not matching hop's own tip; in-place write abandons the specs' atomic-write guarantee | S:90 R:80 A:85 D:90 |
| 7 | Certain | Out of scope: `WriteStarter`/`EnsureSkeleton` (os.WriteFile already follows links), indentation pinning, repair of already-broken setups | Discussed — explicitly excluded; indent pinning is a separate decision | S:90 R:85 A:90 D:90 |
| 8 | Certain | No new flags/env vars/subcommands; `wrote:` keeps printing the unresolved `~/.config/hop/hop.yaml` path | Discussed + Constitution III/VI; cmd layer prints `configPath`, which this change does not touch | S:90 R:90 A:95 D:95 |
| 9 | Certain | Change type: bug fix (`fix`) | Discussed — "Change type. Bug fix." | S:95 R:95 A:95 D:95 |
| 10 | Confident | Tests: one required `AppendURL` symlink case asserting still-a-symlink, target content, target mode; `RemoveURL` case and unwritable-target-dir case recommended | Required asserts discussed; extra cases are cheap and follow existing test patterns (lines 178, 217, 466); exact count is a plan-time detail | S:75 R:90 A:80 D:65 |
| 11 | Confident | Spec edits: config-resolution.md line 285 and architecture.md lines 157 + 255 need wording; architecture.md 210 and cli-surface.md 251 stay (optional tweak); add a symlink G/W/T scenario to config-resolution.md | Verified each line; description asked to "check which actually need a wording change" — 210/251 remain accurate at their altitude | S:70 R:90 A:80 D:65 |
| 12 | Confident | Memory: modify wrapper-boundaries, package-layout, add-register, and add a short safety note in init-bootstrap; search-order and cli/subcommands need no change | Description listed the four candidates and asked whether init-bootstrap needs a note — a one-line note closes the loop on the tip; easily revised at hydrate | S:70 R:90 A:80 D:70 |
| 13 | Certain | Update the `atomicWrite` doc comment to describe write-through-symlink behavior | Standard practice; existing comment describes the temp+rename contract and would otherwise be incomplete | S:60 R:95 A:85 D:85 |
| 14 | Certain | Tests compare `os.Readlink` / content / mode rather than resolved path strings (macOS `/var` → `/private/var` symlinked TempDir) | Cross-platform constraint (constitution); memory already notes this macOS TempDir quirk in add-register | S:60 R:90 A:85 D:80 |

14 assumptions (11 certain, 3 confident, 0 tentative, 0 unresolved).
