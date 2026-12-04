package worktree

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mergeWithDirtyRoot commits branchFile in a stage worktree, edits README.md in the root
// checkout without committing it (like a todo added while the stage ran), and merges.
func mergeWithDirtyRoot(t *testing.T, branchFile string, stage bool) (string, error) {
	t.Helper()
	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}
	if err := app.Create("stage"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	wt := WorktreePath(dir, "stage")
	writeFile(t, filepath.Join(wt, branchFile), "from the stage\n")
	runGitIn(t, wt, "add", branchFile)
	runGitIn(t, wt, "commit", "-m", "stage work")

	writeFile(t, filepath.Join(dir, "README.md"), "# test\n- new todo\n")
	if stage {
		runGitIn(t, dir, "add", "README.md")
	}
	return dir, app.Merge("stage")
}

func TestMergeKeepsUnrelatedUncommittedEdits(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir, err := mergeWithDirtyRoot(t, "feature.txt", false)
	if err != nil {
		t.Fatalf("Merge refused an uncommitted edit the branch doesn't touch: %v", err)
	}
	if !fileExists(filepath.Join(dir, "feature.txt")) {
		t.Error("branch's file not merged")
	}
	got, _ := os.ReadFile(filepath.Join(dir, "README.md"))
	if string(got) != "# test\n- new todo\n" {
		t.Errorf("uncommitted edit lost: README.md = %q", got)
	}
	if st := gitOutputIn(t, dir, "status", "--porcelain", "--untracked-files=no"); st != "M README.md" {
		t.Errorf("uncommitted edit should stay uncommitted, status = %q", st)
	}
}

func TestMergeRefusesWhenBranchTouchesAnUncommittedFile(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	dir, err := mergeWithDirtyRoot(t, "README.md", false)
	if err == nil || !strings.Contains(err.Error(), "README.md") {
		t.Fatalf("Merge error = %v, want a refusal naming README.md", err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "README.md"))
	if string(got) != "# test\n- new todo\n" {
		t.Errorf("uncommitted edit lost: README.md = %q", got)
	}
}

func TestMergeRefusesStagedChanges(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)

	if _, err := mergeWithDirtyRoot(t, "feature.txt", true); err == nil {
		t.Fatal("Merge accepted staged changes, which would land in the merge commit")
	}
}
