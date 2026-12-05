# Plan: Write Through Symlinked Config

**Change**: 261205-kvqm-write-through-symlinked-config
**Intake**: `intake.md`

## Requirements

### yamled: Atomic write through symlinks

#### R1: Writes replace the symlink's target, not the link
`internal/yamled.atomicWrite` MUST resolve symlinks on its `path` argument (`filepath.EvalSymlinks`) before creating the temp file, so that the temp file is created in the resolved target's directory and the rename replaces the resolved target. A symlinked `hop.yaml` MUST still be a symlink to the same target after any yamled write, and the target MUST hold the new content. All four writers (`AppendURL`, `RemoveURL`, `EnsureGroup`, `MergeScan`) inherit this through `atomicWrite`; none of them changes.

- **GIVEN** `<cfg>/hop.yaml` is a symlink to `<dotfiles>/hop.yaml`, which contains a `default` flat group with one URL
- **WHEN** `AppendURL(<cfg>/hop.yaml, "default", <new-url>)` succeeds
- **THEN** `<cfg>/hop.yaml` is still a symlink
- **AND** `os.Readlink` on it returns the same target string as before the write
- **AND** `<dotfiles>/hop.yaml` contains both URLs

- **GIVEN** the same symlinked layout
- **WHEN** `RemoveURL(<cfg>/hop.yaml, "default", <existing-url>)` succeeds
- **THEN** the link is preserved and `<dotfiles>/hop.yaml` no longer contains the URL

#### R2: Resolution failure falls back to the unresolved path
When `filepath.EvalSymlinks(path)` returns an error, `atomicWrite` MUST continue with the original `path` unchanged (the pre-change behavior). It MUST NOT return the resolution error.

- **GIVEN** `path` is a regular (non-symlink) file
- **WHEN** any yamled writer runs
- **THEN** behavior is identical to before this change (existing tests keep passing unmodified)

#### R3: Atomicity and mode preservation hold for the resolved target
The temp file MUST be created in the resolved target's directory (same filesystem as the target), the target's permission bits MUST survive the write, and no `*.tmp.*` file MAY remain in either the link's directory or the target's directory after a successful write.

- **GIVEN** `<cfg>/hop.yaml` is a symlink to `<dotfiles>/hop.yaml` whose mode is `0640`
- **WHEN** `AppendURL` writes through the link
- **THEN** `<dotfiles>/hop.yaml` has mode `0640`
- **AND** neither `<cfg>/` nor `<dotfiles>/` contains a leftover temp file

#### R4: An unwritable target directory fails the write without breaking the link
When the resolved target's directory is not writable, `atomicWrite` MUST return an error (the existing `yamled: create temp in <dir>: …` path). The symlink MUST remain a symlink and the target's content MUST be unchanged. There MUST be no fallback to writing beside the link.

- **GIVEN** `<cfg>/hop.yaml` is a symlink to `<dotfiles>/hop.yaml` and `<dotfiles>/` has mode `0555`
- **WHEN** `AppendURL` is called through the link (as a non-root user)
- **THEN** it returns a non-nil error
- **AND** `<cfg>/hop.yaml` is still a symlink to the same target
- **AND** `<dotfiles>/hop.yaml` is byte-for-byte unchanged

### Specs: Config write wording

#### R5: Specs describe write-through-symlink behavior
`docs/specs/config-resolution.md` and `docs/specs/architecture.md` MUST state that the atomic config write resolves symlinks first, replaces the link's target, and preserves the link. `docs/specs/config-resolution.md` MUST carry a GIVEN/WHEN/THEN scenario for a symlinked `hop.yaml`.

- **GIVEN** a reader looks up how hop writes `hop.yaml`
- **WHEN** they read `config-resolution.md` § Comment-Preserving Writes or `architecture.md` (the `AppendURL` row and Security Design Decision 4)
- **THEN** each passage says a symlinked `hop.yaml` is written through to its target

### Non-Goals

- `WriteStarter` / `EnsureSkeleton` (`src/internal/config/config.go`) — they use `os.WriteFile`, which already follows symlinks.
- Pinning the YAML encoder indent — the one-time 4-space re-indent of a 2-space dotfiles copy is a separate decision.
- Detecting or repairing configs whose link was already replaced by a regular file.
- Any CLI surface change — no new flags, env vars, or subcommands; `wrote: <path>` keeps printing the unresolved `~/.config/hop/hop.yaml` path.
- Unrelated stale spec content (`hop config scan` references, `$HOP_CONFIG` in config-resolution.md Design Decision 6).
- `docs/specs/cli-surface.md` line 251 and `docs/specs/architecture.md` line 210 — still accurate at their altitude; left unchanged.

### Design Decisions

#### Resolve the symlink, then temp-file + rename beside the target
**Decision**: `atomicWrite` calls `filepath.EvalSymlinks(path)` first and, on success, uses the resolved path for the stat, the temp file's directory, and the rename.
**Why**: `rename(2)` onto a symlink replaces the link itself. hop's own `config init` tip tells users to symlink `~/.config/hop/hop.yaml` into their dotfiles, so every write silently detached the synced copy. Resolving first keeps the temp+rename atomicity guarantee while writing to the real file.
**Rejected**: (a) Telling users to symlink the whole `~/.config/hop` directory — a workaround in the user's dotfiles tooling that contradicts hop's own file-level tip. (b) Non-atomic in-place write through the link (`os.WriteFile`) — a crash mid-write could leave a truncated `hop.yaml`.
*Introduced by*: 261205-kvqm-write-through-symlinked-config

## Tasks

### Phase 2: Core Implementation

- [x] T001 Add symlink resolution at the top of `atomicWrite` in `src/internal/yamled/yamled.go` (`filepath.EvalSymlinks(path)`; reassign `path` on success, fall through on error) and update the function's doc comment to describe write-through-symlink behavior <!-- R1, R2 -->
- [x] T002 Add symlink tests to `src/internal/yamled/yamled_test.go`: `TestAppendURLWritesThroughSymlink` (link preserved, `Readlink` unchanged, target content, target mode `0640`, no leftover temp files), `TestRemoveURLWritesThroughSymlink`, and `TestAppendURLSymlinkUnwritableTargetDirFails` (skips as root); run `go test ./internal/yamled/...` and the full suite <!-- R1, R3, R4 -->

### Phase 4: Polish

- [x] T003 [P] Update `docs/specs/config-resolution.md` § Comment-Preserving Writes: reword the "temp file + `os.Rename`" bullet for write-through-symlink and add the symlinked-`hop.yaml` GIVEN/WHEN/THEN scenario <!-- R5 -->
- [x] T004 [P] Update `docs/specs/architecture.md`: the `AppendURL` row (line 157) and Security Design Decision 4 (line 255) to say symlinks are resolved first and the link is preserved <!-- R5 -->

## Acceptance

### Functional Completeness

- [x] A-001 R1: `atomicWrite` resolves symlinks before computing the temp directory, and a write through a symlinked path leaves the link in place with the target holding the new content <!-- verified: yamled.go:338-343 resolves before `dir` (line 344); e2e `hop rm hop --yes` through a symlinked HOME config kept the link and updated the target -->
- [x] A-002 R2: When `EvalSymlinks` fails, `atomicWrite` proceeds with the original path and does not surface the resolution error <!-- verified: `if resolved, err := filepath.EvalSymlinks(path); err == nil` (yamled.go:341) discards the error; scratch-only internal test with a dangling link returned nil and wrote via the original path -->
- [x] A-003 R3: The temp file is created in the resolved target's directory and the target's permission bits are preserved <!-- verified: `dir` and `os.Stat` now use the resolved path (yamled.go:344, :350); TestAppendURLWritesThroughSymlink asserts 0640 kept; scratch chained-link test kept 0600 -->
- [x] A-004 R4: An unwritable target directory produces an error with the link and target both untouched <!-- verified: TestAppendURLSymlinkUnwritableTargetDirFails passes; fails when the fix is removed (mutation check) -->
- [x] A-005 R5: `config-resolution.md` and `architecture.md` describe write-through-symlink behavior, and `config-resolution.md` has a symlink scenario <!-- verified: config-resolution.md:285-286 bullet + GIVEN/WHEN/THEN at :296-299; architecture.md:157 AppendURL row and :255 Design Decision 4 -->

### Behavioral Correctness

- [x] A-006 R1: Writing through a symlinked `hop.yaml` no longer replaces the link with a regular file (the reproduced bug is gone for both the `AppendURL` and `RemoveURL` paths) <!-- verified: with the fix removed, both TestAppendURLWritesThroughSymlink and TestRemoveURLWritesThroughSymlink fail with "no longer a symlink"; e2e `hop add` through a stow-style relative link also kept the link -->
- [x] A-007 R2: All pre-existing yamled tests pass unmodified (regular-file behavior is unchanged) <!-- verified: diff adds tests only (no existing test edited); `cd src && go test ./... -count=1` all packages ok -->

### Scenario Coverage

- [x] A-008 R1: A test exercises `AppendURL` through a symlink and asserts still-a-symlink, unchanged `Readlink`, and target content <!-- verified: TestAppendURLWritesThroughSymlink (yamled_test.go:1019) via assertSymlinkTo (Lstat + Readlink) and content check -->
- [x] A-009 R1: A test exercises `RemoveURL` through a symlink and asserts the link is preserved and the target updated <!-- verified: TestRemoveURLWritesThroughSymlink (yamled_test.go:1050) -->
- [x] A-010 R3: A test asserts the target's non-default mode (`0640`) survives and no `*.tmp.*` file is left in either directory <!-- verified: yamled_test.go:1038-1045 (mode 0640) and assertNoTempFiles on both dirs (:1047) -->

### Edge Cases & Error Handling

- [x] A-011 R4: A test (skipped as root) asserts that a read-only target directory yields an error, the link is still a symlink, and the target content is unchanged <!-- verified: yamled_test.go:1071-1098, Getuid()==0 skip, error + assertSymlinkTo + byte-equal target -->
- [x] A-012 R1: Tests compare `os.Readlink` output, content, and mode rather than resolved path strings, so they pass on macOS where `t.TempDir()` sits behind a `/var` → `/private/var` symlink <!-- verified: symlinkedConfig returns the strings passed to os.Symlink; assertSymlinkTo compares Readlink output; no resolved-path string comparisons -->

### Code Quality

- [x] A-013 Pattern consistency: New code and tests follow the naming, error-wrapping, and test-layout patterns of the surrounding `yamled` code <!-- verified: chmod/defer/skip pattern mirrors TestAppendURLLeavesOriginalOnTempCreateFail; production code adds no new error formats -->
- [x] A-014 No unnecessary duplication: Existing helpers are reused; no new utility duplicates one already in the repo <!-- verified: no existing symlink/temp-leftover test helper in src/ to reuse; the three new helpers each have 2-3 call sites -->
- [x] A-015 Readability over cleverness: The resolution step is a short, commented block; no new abstraction is introduced for it <!-- verified: 3-line `if` block with a 3-line why-comment; no new abstraction -->
- [x] A-016 No god functions: `atomicWrite` stays focused; new test functions are not oversized without reason <!-- verified: atomicWrite grows by 6 lines; new tests are 18-30 lines each -->
- [x] A-017 No magic values: Test file modes and fixtures are self-explanatory at their point of use (matching existing tests) <!-- verified: 0o640 commented as deliberately non-default; symlinkFixture const named; 0o555/0o755 match existing tests -->

## Notes

- Check items as you review: `- [x]`
- All acceptance items must pass before `/fab-continue` (hydrate)
- If an item is not applicable, mark checked and prefix with **N/A**: `- [x] A-NNN **N/A**: {reason}`

## Deletion Candidates

None — this fix adds one resolution step inside `atomicWrite` and makes no existing code redundant. The mode-capture `os.Stat` (`src/internal/yamled/yamled.go:350`) already followed symlinks and stays necessary; all four writers keep calling `atomicWrite` unchanged.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Three tests: `AppendURL` through a symlink, `RemoveURL` through a symlink, and an unwritable-target-directory failure case | Intake left the count to the plan (one required, two recommended); all three are cheap, mirror existing tests, and each covers a distinct requirement (R1/R3, R1 on the reproduced path, R4) | S:75 R:95 A:85 D:75 |
| 2 | Certain | R2 (fallback) is covered by the existing regular-file tests passing unmodified, not by a new dangling-link test | Every yamled writer reads the file before writing, so a dangling link fails at `os.ReadFile` and never reaches `atomicWrite`; the fallback branch is unreachable through the exported API | S:65 R:95 A:90 D:80 |
| 3 | Confident | Leave `docs/specs/cli-surface.md` line 251 and `docs/specs/architecture.md` line 210 unchanged | Intake marked both optional; they stay accurate and cli-surface links to architecture.md, which carries the detail | S:70 R:95 A:80 D:65 |
| 4 | Certain | Memory updates (`wrapper-boundaries`, `package-layout`, `add-register`, `init-bootstrap`) happen at hydrate, not as apply tasks | Pipeline contract — `docs/memory/` is written by the hydrate stage | S:80 R:95 A:95 D:95 |

4 assumptions (3 certain, 1 confident, 0 tentative).
