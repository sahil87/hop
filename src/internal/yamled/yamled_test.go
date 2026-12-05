package yamled

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sahil87/hop/internal/config"
)

func TestAppendURLFlatList(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `# top comment
config:
  code_root: ~/code

repos:
  default:
    - git@github.com:sahil87/hop.git    # the locator tool
    - git@github.com:sahil87/wt.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := AppendURL(path, "default", "git@github.com:sahil87/webapp.git"); err != nil {
		t.Fatalf("AppendURL: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	gotStr := string(got)

	if !strings.Contains(gotStr, "# top comment") {
		t.Errorf("top comment lost; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "# the locator tool") {
		t.Errorf("inline comment lost; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "git@github.com:sahil87/webapp.git") {
		t.Errorf("appended URL missing; got:\n%s", gotStr)
	}
	// Order check: webapp should appear after wt
	wtIdx := strings.Index(gotStr, "wt.git")
	webappIdx := strings.Index(gotStr, "webapp.git")
	if wtIdx < 0 || webappIdx < 0 || webappIdx < wtIdx {
		t.Errorf("appended URL not at end of list; got:\n%s", gotStr)
	}
}

func TestAppendURLMapGroup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  vendor:
    dir: ~/vendor
    urls:
      - git@github.com:vendor/tool-a.git    # first vendor tool
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := AppendURL(path, "vendor", "git@github.com:vendor/tool-b.git"); err != nil {
		t.Fatalf("AppendURL: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	gotStr := string(got)

	if !strings.Contains(gotStr, "# first vendor tool") {
		t.Errorf("inline comment lost; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "tool-b.git") {
		t.Errorf("appended URL missing; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "dir: ~/vendor") {
		t.Errorf("dir field lost; got:\n%s", gotStr)
	}
}

func TestAppendURLMissingGroup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  default:
    - git@github.com:sahil87/hop.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	err := AppendURL(path, "experiments", "git@github.com:foo/bar.git")
	if err == nil {
		t.Fatal("expected error for missing group, got nil")
	}
	if !strings.Contains(err.Error(), "experiments") || !strings.Contains(err.Error(), "not found") {
		t.Errorf("unexpected error message: %v", err)
	}
	if !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("expected errors.Is(err, ErrGroupNotFound), got %v", err)
	}

	// Verify file is unchanged
	got, _ := os.ReadFile(path)
	if string(got) != original {
		t.Errorf("file was modified despite error; got:\n%s", got)
	}
}

func TestAppendURLMapGroupNoUrls(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  vendor:
    dir: ~/vendor
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	err := AppendURL(path, "vendor", "git@github.com:vendor/tool.git")
	if err == nil {
		t.Fatal("expected error for map-shaped group missing urls, got nil")
	}
	if !strings.Contains(err.Error(), "no 'urls' field") {
		t.Errorf("unexpected error message: %v", err)
	}

	got, _ := os.ReadFile(path)
	if string(got) != original {
		t.Errorf("file was modified despite error; got:\n%s", got)
	}
}

// TestAppendURLNonDefaultIndentRoundTrips verifies that even when the source
// file uses non-default indentation, the round-trip succeeds and the resulting
// file remains valid YAML containing both the original and appended URLs.
// (Indentation itself is normalized to yaml.v3's defaults — see yamled.go.)
func TestAppendURLNonDefaultIndentRoundTrips(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := "repos:\n    default:\n        - git@github.com:foo/a.git\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := AppendURL(path, "default", "git@github.com:foo/b.git"); err != nil {
		t.Fatalf("AppendURL: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	gotStr := string(got)
	if !strings.Contains(gotStr, "b.git") {
		t.Errorf("appended URL missing; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "a.git") {
		t.Errorf("original URL missing; got:\n%s", gotStr)
	}
}

// TestAppendURLLeavesOriginalOnTempCreateFail verifies that when the parent
// directory is read-only (so os.CreateTemp fails before any write), AppendURL
// returns an error and the original file is left untouched. This exercises the
// "tmp creation fails" branch of atomicWrite, not the rename-failure branch —
// rename failure is much harder to provoke deterministically across platforms.
func TestAppendURLLeavesOriginalOnTempCreateFail(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("test relies on permission denial; skipping when running as root")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  default:
    - git@github.com:foo/a.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	// chmod the directory to read-only — temp file creation will fail.
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	defer os.Chmod(dir, 0o755)

	err := AppendURL(path, "default", "git@github.com:foo/b.git")
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	// Restore perms and verify original unchanged.
	os.Chmod(dir, 0o755)
	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatalf("read: %v", readErr)
	}
	if string(got) != original {
		t.Errorf("file was modified despite error; got:\n%s", got)
	}
}

// TestAppendURLPreservesFileMode verifies that AppendURL retains the original
// file's permissions on the replacement, instead of inheriting os.CreateTemp's
// 0600 default. Regression guard for the perm-downgrade reported in PR #5.
func TestAppendURLPreservesFileMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  default:
    - git@github.com:foo/a.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := AppendURL(path, "default", "git@github.com:foo/b.git"); err != nil {
		t.Fatalf("AppendURL: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Errorf("file mode = %o, want 0644 (yamled must preserve original perms, not adopt CreateTemp's 0600)", got)
	}
}

// --- MergeScan / RenderScan tests ----------------------------------------

func TestMergeScanCreatesDefaultGroupWhenAbsent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  vendor:
    dir: ~/vendor
    urls:
      - git@github.com:vendor/tool.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	plan := ScanPlan{
		DefaultURLs: []string{"git@github.com:foo/bar.git"},
	}
	if err := MergeScan(path, plan); err != nil {
		t.Fatalf("MergeScan: %v", err)
	}
	got, _ := os.ReadFile(path)
	gotStr := string(got)

	if !strings.Contains(gotStr, "default:") {
		t.Errorf("default group not created; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "git@github.com:foo/bar.git") {
		t.Errorf("URL not appended; got:\n%s", gotStr)
	}
	// vendor preserved.
	if !strings.Contains(gotStr, "vendor:") || !strings.Contains(gotStr, "git@github.com:vendor/tool.git") {
		t.Errorf("vendor group lost; got:\n%s", gotStr)
	}
}

func TestMergeScanAppendsToExistingDefault(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  default:
    - git@github.com:foo/a.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	plan := ScanPlan{
		DefaultURLs: []string{"git@github.com:foo/b.git"},
	}
	if err := MergeScan(path, plan); err != nil {
		t.Fatalf("MergeScan: %v", err)
	}
	got, _ := os.ReadFile(path)
	gotStr := string(got)
	aIdx := strings.Index(gotStr, "a.git")
	bIdx := strings.Index(gotStr, "b.git")
	if aIdx < 0 || bIdx < 0 || bIdx < aIdx {
		t.Errorf("expected b after a in default group; got:\n%s", gotStr)
	}
}

func TestMergeScanDedupesAcrossAllGroups(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  vendor:
    - git@github.com:foo/bar.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	plan := ScanPlan{
		DefaultURLs: []string{"git@github.com:foo/bar.git"}, // already in vendor
	}
	if err := MergeScan(path, plan); err != nil {
		t.Fatalf("MergeScan: %v", err)
	}
	got, _ := os.ReadFile(path)
	gotStr := string(got)
	// URL must NOT appear under default — silently dropped by dedup.
	if strings.Contains(gotStr, "default:") {
		t.Errorf("default group should not have been created (URL was a dup); got:\n%s", gotStr)
	}
	// And the URL is still in vendor.
	if strings.Count(gotStr, "git@github.com:foo/bar.git") != 1 {
		t.Errorf("expected URL exactly once (no dup); got:\n%s", gotStr)
	}
}

func TestMergeScanInventedGroupAsMapShape(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  default:
    - git@github.com:owner/known.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	plan := ScanPlan{
		InventedGroups: []InventedGroup{
			{Name: "vendor", Dir: "~/vendor", URLs: []string{"git@github.com:vendor/tool.git"}},
		},
	}
	if err := MergeScan(path, plan); err != nil {
		t.Fatalf("MergeScan: %v", err)
	}
	got, _ := os.ReadFile(path)
	gotStr := string(got)
	if !strings.Contains(gotStr, "vendor:") {
		t.Errorf("vendor group missing; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "dir: ~/vendor") {
		t.Errorf("vendor.dir missing; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "git@github.com:vendor/tool.git") {
		t.Errorf("vendor URL missing; got:\n%s", gotStr)
	}
	// Order: default before vendor (existing groups first; invented after).
	defIdx := strings.Index(gotStr, "default:")
	venIdx := strings.Index(gotStr, "vendor:")
	if defIdx < 0 || venIdx < 0 || venIdx < defIdx {
		t.Errorf("expected default before vendor; got:\n%s", gotStr)
	}
}

func TestMergeScanPreservesComments(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `# top-level comment
config:
  code_root: ~/code

repos:
  default:
    - git@github.com:foo/a.git    # inline comment on a
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	plan := ScanPlan{DefaultURLs: []string{"git@github.com:foo/b.git"}}
	if err := MergeScan(path, plan); err != nil {
		t.Fatalf("MergeScan: %v", err)
	}
	got, _ := os.ReadFile(path)
	gotStr := string(got)
	if !strings.Contains(gotStr, "# top-level comment") {
		t.Errorf("top comment lost; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "# inline comment on a") {
		t.Errorf("inline comment lost; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "b.git") {
		t.Errorf("appended URL missing; got:\n%s", gotStr)
	}
}

func TestMergeScanInventedGroupOrderPreserved(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	if err := os.WriteFile(path, []byte("repos:\n  default: []\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	// Caller pre-sorts alphabetically per spec; we verify that the
	// caller-given order is preserved verbatim.
	plan := ScanPlan{
		InventedGroups: []InventedGroup{
			{Name: "alpha", Dir: "~/a", URLs: []string{"git@github.com:owner/alpha.git"}},
			{Name: "mango", Dir: "~/m", URLs: []string{"git@github.com:owner/mango.git"}},
			{Name: "zebra", Dir: "~/z", URLs: []string{"git@github.com:owner/zebra.git"}},
		},
	}
	if err := MergeScan(path, plan); err != nil {
		t.Fatalf("MergeScan: %v", err)
	}
	got, _ := os.ReadFile(path)
	gotStr := string(got)
	// Verify positional order alpha < mango < zebra.
	idxA := strings.Index(gotStr, "alpha:")
	idxM := strings.Index(gotStr, "mango:")
	idxZ := strings.Index(gotStr, "zebra:")
	if idxA < 0 || idxM < 0 || idxZ < 0 || !(idxA < idxM && idxM < idxZ) {
		t.Errorf("invented groups out of order; got:\n%s", gotStr)
	}
}

func TestRenderScanMatchesMergeScan(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  default:
    - git@github.com:foo/a.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	plan := ScanPlan{
		DefaultURLs: []string{"git@github.com:foo/b.git"},
		InventedGroups: []InventedGroup{
			{Name: "vendor", Dir: "~/vendor", URLs: []string{"git@github.com:vendor/tool.git"}},
		},
	}
	rendered, err := RenderScan(path, plan)
	if err != nil {
		t.Fatalf("RenderScan: %v", err)
	}

	if err := MergeScan(path, plan); err != nil {
		t.Fatalf("MergeScan: %v", err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(rendered) != string(written) {
		t.Errorf("RenderScan and MergeScan produced different bytes:\nRENDER:\n%s\n---\nWRITE:\n%s", rendered, written)
	}
}

func TestMergeScanPreservesFileMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	if err := os.WriteFile(path, []byte("repos:\n  default: []\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := MergeScan(path, ScanPlan{DefaultURLs: []string{"git@github.com:foo/x.git"}}); err != nil {
		t.Fatalf("MergeScan: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("file mode = %o, want 0600 (preserved from original)", got)
	}
}

func TestMergeScanLeavesOriginalOnTempCreateFail(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("test relies on permission denial; skipping when running as root")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := "repos:\n  default:\n    - git@github.com:foo/a.git\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	defer os.Chmod(dir, 0o755)

	err := MergeScan(path, ScanPlan{DefaultURLs: []string{"git@github.com:foo/b.git"}})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	os.Chmod(dir, 0o755)
	got, _ := os.ReadFile(path)
	if string(got) != original {
		t.Errorf("file modified despite error; got:\n%s", got)
	}
}

// --- RemoveURL tests ------------------------------------------------------

func TestRemoveURLFlatList(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `# top comment
config:
  code_root: ~/code

repos:
  default:
    - git@github.com:sahil87/hop.git    # the locator tool
    - git@github.com:sahil87/wt.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := RemoveURL(path, "default", "git@github.com:sahil87/wt.git"); err != nil {
		t.Fatalf("RemoveURL: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	gotStr := string(got)

	if strings.Contains(gotStr, "wt.git") {
		t.Errorf("removed URL still present; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "hop.git") {
		t.Errorf("surviving URL missing; got:\n%s", gotStr)
	}
	// Comment on the surviving line preserved.
	if !strings.Contains(gotStr, "# the locator tool") {
		t.Errorf("inline comment lost; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "# top comment") {
		t.Errorf("top comment lost; got:\n%s", gotStr)
	}
}

func TestRemoveURLMapGroup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  vendor:
    dir: ~/vendor
    urls:
      - git@github.com:vendor/tool-a.git    # first vendor tool
      - git@github.com:vendor/tool-b.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := RemoveURL(path, "vendor", "git@github.com:vendor/tool-a.git"); err != nil {
		t.Fatalf("RemoveURL: %v", err)
	}

	got, _ := os.ReadFile(path)
	gotStr := string(got)
	if strings.Contains(gotStr, "tool-a.git") {
		t.Errorf("removed URL still present; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "tool-b.git") {
		t.Errorf("surviving URL missing; got:\n%s", gotStr)
	}
	// dir field preserved.
	if !strings.Contains(gotStr, "dir: ~/vendor") {
		t.Errorf("dir field lost; got:\n%s", gotStr)
	}
}

func TestRemoveURLLastLeavesEmptyFlatGroup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  default:
    - git@github.com:sahil87/hop.git
  vendor:
    - git@github.com:vendor/tool.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := RemoveURL(path, "default", "git@github.com:sahil87/hop.git"); err != nil {
		t.Fatalf("RemoveURL: %v", err)
	}

	got, _ := os.ReadFile(path)
	gotStr := string(got)
	if strings.Contains(gotStr, "hop.git") {
		t.Errorf("removed URL still present; got:\n%s", gotStr)
	}
	// The default group key MUST remain (empty-group placeholder, Assumption 5).
	if !strings.Contains(gotStr, "default:") {
		t.Errorf("empty group key deleted; want placeholder; got:\n%s", gotStr)
	}
	// vendor untouched.
	if !strings.Contains(gotStr, "vendor:") || !strings.Contains(gotStr, "tool.git") {
		t.Errorf("vendor group lost; got:\n%s", gotStr)
	}

	// The placeholder must still parse as a valid empty group.
	if _, err := config.Load(path); err != nil {
		t.Errorf("empty-group placeholder no longer parses: %v\n%s", err, gotStr)
	}
}

func TestRemoveURLLastLeavesEmptyMapGroup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  vendor:
    dir: ~/vendor
    urls:
      - git@github.com:vendor/tool.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := RemoveURL(path, "vendor", "git@github.com:vendor/tool.git"); err != nil {
		t.Fatalf("RemoveURL: %v", err)
	}

	got, _ := os.ReadFile(path)
	gotStr := string(got)
	if strings.Contains(gotStr, "tool.git") {
		t.Errorf("removed URL still present; got:\n%s", gotStr)
	}
	// Group key + dir preserved (empty urls placeholder).
	if !strings.Contains(gotStr, "vendor:") {
		t.Errorf("empty group key deleted; want placeholder; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "dir: ~/vendor") {
		t.Errorf("dir field lost on empty placeholder; got:\n%s", gotStr)
	}
	if _, err := config.Load(path); err != nil {
		t.Errorf("empty-group placeholder no longer parses: %v\n%s", err, gotStr)
	}
}

func TestRemoveURLPreservesOtherComments(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `# top-level comment
config:
  code_root: ~/code

repos:
  default:
    - git@github.com:foo/a.git    # keep me
    - git@github.com:foo/b.git    # drop the entry below, not me
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := RemoveURL(path, "default", "git@github.com:foo/b.git"); err != nil {
		t.Fatalf("RemoveURL: %v", err)
	}

	got, _ := os.ReadFile(path)
	gotStr := string(got)
	if !strings.Contains(gotStr, "# top-level comment") {
		t.Errorf("top comment lost; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "# keep me") {
		t.Errorf("surviving inline comment lost; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "a.git") {
		t.Errorf("surviving URL missing; got:\n%s", gotStr)
	}
	if strings.Contains(gotStr, "b.git") {
		t.Errorf("removed URL still present; got:\n%s", gotStr)
	}
}

func TestRemoveURLNotFoundIsForgiving(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  default:
    - git@github.com:sahil87/hop.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	err := RemoveURL(path, "default", "git@github.com:nobody/missing.git")
	if err == nil {
		t.Fatal("expected ErrURLNotFound, got nil")
	}
	if !errors.Is(err, ErrURLNotFound) {
		t.Errorf("expected errors.Is(err, ErrURLNotFound), got %v", err)
	}
	// File unchanged.
	got, _ := os.ReadFile(path)
	if string(got) != original {
		t.Errorf("file modified despite not-found; got:\n%s", got)
	}
}

func TestRemoveURLGroupNotFoundIsForgiving(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  default:
    - git@github.com:sahil87/hop.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	err := RemoveURL(path, "experiments", "git@github.com:sahil87/hop.git")
	if err == nil {
		t.Fatal("expected ErrGroupNotFound, got nil")
	}
	if !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("expected errors.Is(err, ErrGroupNotFound), got %v", err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != original {
		t.Errorf("file modified despite group-not-found; got:\n%s", got)
	}
}

// --- WouldRemoveURL tests -------------------------------------------------

// TestWouldRemoveURLReportsRemovableWithoutWriting asserts the read-only preview
// half of RemoveURL: it returns nil for a URL that IS present, and never writes
// (the file is byte-for-byte unchanged) — the contract `hop rm --dry-run` relies
// on to preview through the same locate logic the live path runs.
func TestWouldRemoveURLReportsRemovableWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  default:
    - git@github.com:sahil87/hop.git
    - git@github.com:sahil87/wt.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := WouldRemoveURL(path, "default", "git@github.com:sahil87/wt.git"); err != nil {
		t.Errorf("WouldRemoveURL on a present URL: want nil, got %v", err)
	}
	// The preview must NOT write — file byte-for-byte unchanged.
	got, _ := os.ReadFile(path)
	if string(got) != original {
		t.Errorf("WouldRemoveURL modified the file; got:\n%s", got)
	}
}

// TestWouldRemoveURLForgivingSentinels asserts WouldRemoveURL surfaces the same
// ErrURLNotFound / ErrGroupNotFound sentinels as RemoveURL for a missing URL and
// a missing group, still writing nothing — so the caller's forgiving no-op
// branch fires identically for a live removal and a dry-run.
func TestWouldRemoveURLForgivingSentinels(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  default:
    - git@github.com:sahil87/hop.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := WouldRemoveURL(path, "default", "git@github.com:nobody/missing.git"); !errors.Is(err, ErrURLNotFound) {
		t.Errorf("missing URL: want ErrURLNotFound, got %v", err)
	}
	if err := WouldRemoveURL(path, "experiments", "git@github.com:sahil87/hop.git"); !errors.Is(err, ErrGroupNotFound) {
		t.Errorf("missing group: want ErrGroupNotFound, got %v", err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != original {
		t.Errorf("WouldRemoveURL modified the file on a not-found preview; got:\n%s", got)
	}
}

// --- EnsureGroup tests ----------------------------------------------------

func TestEnsureGroupCreatesWhenAbsentOnSkeleton(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	// The minimal skeleton EnsureSkeleton writes.
	if err := os.WriteFile(path, []byte("repos: {}\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := EnsureGroup(path, "default"); err != nil {
		t.Fatalf("EnsureGroup: %v", err)
	}

	got, _ := os.ReadFile(path)
	gotStr := string(got)
	if !strings.Contains(gotStr, "default:") {
		t.Errorf("default group not created; got:\n%s", gotStr)
	}
	// The result must parse as a valid empty group (rule: AppendURL can target it).
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("created group does not parse: %v\n%s", err, gotStr)
	}
	found := false
	for _, g := range cfg.Groups {
		if g.Name == "default" {
			found = true
			if len(g.URLs) != 0 {
				t.Errorf("expected empty default group, got URLs %v", g.URLs)
			}
		}
	}
	if !found {
		t.Errorf("default group not present after EnsureGroup; got:\n%s", gotStr)
	}
}

func TestEnsureGroupCreatesNamedGroup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	if err := os.WriteFile(path, []byte("repos: {}\n"), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := EnsureGroup(path, "vendor"); err != nil {
		t.Fatalf("EnsureGroup: %v", err)
	}
	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), "vendor:") {
		t.Errorf("vendor group not created; got:\n%s", got)
	}
	// AppendURL should now succeed against the created group.
	if err := AppendURL(path, "vendor", "git@github.com:vendor/tool.git"); err != nil {
		t.Fatalf("AppendURL after EnsureGroup: %v", err)
	}
}

func TestEnsureGroupIdempotentWhenPresent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `# top comment
repos:
  default:
    - git@github.com:sahil87/hop.git    # the locator tool
  vendor:
    dir: ~/vendor
    urls:
      - git@github.com:vendor/tool.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := EnsureGroup(path, "default"); err != nil {
		t.Fatalf("EnsureGroup: %v", err)
	}

	// Idempotent: an existing group means a no-op — file byte-for-byte unchanged
	// (comments and all other groups preserved).
	got, _ := os.ReadFile(path)
	if string(got) != original {
		t.Errorf("file modified for existing group (expected no-op); got:\n%s", got)
	}
}

func TestEnsureGroupPreservesExistingGroupsWhenAddingNew(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `# top comment
repos:
  default:
    - git@github.com:sahil87/hop.git    # keep this comment
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	if err := EnsureGroup(path, "vendor"); err != nil {
		t.Fatalf("EnsureGroup: %v", err)
	}
	got, _ := os.ReadFile(path)
	gotStr := string(got)
	if !strings.Contains(gotStr, "# top comment") {
		t.Errorf("top comment lost; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "# keep this comment") {
		t.Errorf("inline comment lost; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "git@github.com:sahil87/hop.git") {
		t.Errorf("existing default URL lost; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "vendor:") {
		t.Errorf("vendor group not created; got:\n%s", gotStr)
	}
}

func TestMergeScanReuseExistingInventedGroupByName(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hop.yaml")
	original := `repos:
  vendor:
    dir: ~/vendor
    urls:
      - git@github.com:vendor/tool-a.git
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	// CLI-layer conflict resolution determined this matches existing vendor;
	// reuse that group rather than create a duplicate.
	plan := ScanPlan{
		InventedGroups: []InventedGroup{
			{Name: "vendor", Dir: "~/vendor", URLs: []string{"git@github.com:vendor/tool-b.git"}},
		},
	}
	if err := MergeScan(path, plan); err != nil {
		t.Fatalf("MergeScan: %v", err)
	}
	got, _ := os.ReadFile(path)
	gotStr := string(got)
	// Both URLs under the single vendor group.
	if strings.Count(gotStr, "vendor:") != 1 {
		t.Errorf("expected single vendor group; got:\n%s", gotStr)
	}
	if !strings.Contains(gotStr, "tool-a.git") || !strings.Contains(gotStr, "tool-b.git") {
		t.Errorf("expected both tools under vendor; got:\n%s", gotStr)
	}
}

// --- symlink write-through tests ------------------------------------------
//
// hop's own `config init` tip tells users to keep hop.yaml in their dotfiles
// and symlink ~/.config/hop/hop.yaml to it. These tests guard that a write
// through such a link replaces the link's target and leaves the link in place.

const symlinkFixture = "repos:\n  default:\n    - git@github.com:foo/a.git\n"

// symlinkedConfig lays out <root>/dotfiles/hop.yaml (the real file, holding
// content with the given mode) and <root>/config/hop/hop.yaml (a symlink to
// it). It returns the link path and the target path exactly as passed to
// os.Symlink, so callers can compare against os.Readlink without depending on
// how the platform resolves t.TempDir() (macOS: /var → /private/var).
func symlinkedConfig(t *testing.T, content string, mode os.FileMode) (link, target string) {
	t.Helper()
	root := t.TempDir()
	dotfiles := filepath.Join(root, "dotfiles")
	cfgDir := filepath.Join(root, "config", "hop")
	for _, d := range []string{dotfiles, cfgDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	target = filepath.Join(dotfiles, "hop.yaml")
	if err := os.WriteFile(target, []byte(content), mode); err != nil {
		t.Fatalf("write target: %v", err)
	}
	// os.WriteFile's mode is filtered by the umask; set it explicitly.
	if err := os.Chmod(target, mode); err != nil {
		t.Fatalf("chmod target: %v", err)
	}
	link = filepath.Join(cfgDir, "hop.yaml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	return link, target
}

// assertSymlinkTo fails the test unless link is still a symlink pointing at
// target.
func assertSymlinkTo(t *testing.T, link, target string) {
	t.Helper()
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("lstat %s: %v", link, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s is no longer a symlink (mode %v); the write replaced the link instead of its target", link, info.Mode())
	}
	got, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("readlink %s: %v", link, err)
	}
	if got != target {
		t.Errorf("symlink target = %q, want %q", got, target)
	}
}

// assertNoTempFiles fails the test if any of dirs still holds an atomicWrite
// temp file.
func assertNoTempFiles(t *testing.T, dirs ...string) {
	t.Helper()
	for _, dir := range dirs {
		leftovers, err := filepath.Glob(filepath.Join(dir, "*.tmp.*"))
		if err != nil {
			t.Fatalf("glob %s: %v", dir, err)
		}
		if len(leftovers) > 0 {
			t.Errorf("leftover temp files in %s: %v", dir, leftovers)
		}
	}
}

func TestAppendURLWritesThroughSymlink(t *testing.T) {
	// 0640 is deliberately not the 0644 default, so preservation is observable.
	link, target := symlinkedConfig(t, symlinkFixture, 0o640)

	if err := AppendURL(link, "default", "git@github.com:foo/b.git"); err != nil {
		t.Fatalf("AppendURL: %v", err)
	}

	assertSymlinkTo(t, link, target)

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	for _, want := range []string{"foo/a.git", "foo/b.git"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("target missing %q; got:\n%s", want, got)
		}
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat target: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o640 {
		t.Errorf("target mode = %o, want 0640 (preserved from original)", mode)
	}

	assertNoTempFiles(t, filepath.Dir(link), filepath.Dir(target))
}

func TestRemoveURLWritesThroughSymlink(t *testing.T) {
	link, target := symlinkedConfig(t, symlinkFixture, 0o644)

	if err := RemoveURL(link, "default", "git@github.com:foo/a.git"); err != nil {
		t.Fatalf("RemoveURL: %v", err)
	}

	assertSymlinkTo(t, link, target)

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	if strings.Contains(string(got), "foo/a.git") {
		t.Errorf("removed URL still present in target; got:\n%s", got)
	}
}

// TestAppendURLSymlinkUnwritableTargetDirFails verifies that when the link's
// target lives in a read-only directory the write fails outright: it must not
// fall back to writing beside the link, which would replace the link.
func TestAppendURLSymlinkUnwritableTargetDirFails(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("test relies on permission denial; skipping when running as root")
	}
	link, target := symlinkedConfig(t, symlinkFixture, 0o644)
	targetDir := filepath.Dir(target)

	if err := os.Chmod(targetDir, 0o555); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	defer os.Chmod(targetDir, 0o755)

	err := AppendURL(link, "default", "git@github.com:foo/b.git")
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	os.Chmod(targetDir, 0o755)
	assertSymlinkTo(t, link, target)
	got, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatalf("read target: %v", readErr)
	}
	if string(got) != symlinkFixture {
		t.Errorf("target was modified despite error; got:\n%s", got)
	}
	assertNoTempFiles(t, filepath.Dir(link))
}
