package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repoOnFeatureBranch is a repo whose remote's default branch is main while the
// primary checkout is on feat/batch, as when a user works on a feature branch.
func repoOnFeatureBranch(t *testing.T) (dir string, app *App) {
	t.Helper()
	dir = setupTestRepo(t)
	bare := filepath.Join(t.TempDir(), "origin.git")
	runGitIn(t, dir, "clone", "-q", "--bare", dir, bare)
	runGitIn(t, dir, "remote", "add", "origin", bare)
	runGitIn(t, dir, "fetch", "-q", "origin")
	runGitIn(t, dir, "remote", "set-head", "origin", "main")
	runGitIn(t, dir, "checkout", "-q", "-b", "feat/batch")
	writeFile(t, filepath.Join(dir, "feat.txt"), "feature work\n")
	runGitIn(t, dir, "add", "feat.txt")
	runGitIn(t, dir, "commit", "-q", "-m", "feature work")
	app = &App{Root: dir, Quiet: true}
	app.PinIntegrationBranch()
	return dir, app
}

func commitInWorktree(t *testing.T, wt, file, content string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(wt, file), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(content)
	f.Close()
	runGitIn(t, wt, "add", file)
	runGitIn(t, wt, "commit", "-q", "-m", "stage: "+file)
}

func TestStageOnFeatureBranchMergesBackIntoIt(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)
	dir, app := repoOnFeatureBranch(t)

	if err := app.Create("1-0-execute"); err != nil {
		t.Fatal(err)
	}
	commitInWorktree(t, WorktreePath(dir, "1-0-execute"), "stage.txt", "stage\n")
	if err := app.Merge("1-0-execute"); err != nil {
		t.Fatalf("Merge: %v (want it merged into feat/batch, the branch the stage started from)", err)
	}
	if !fileExists(filepath.Join(dir, "stage.txt")) {
		t.Error("stage work not on feat/batch")
	}
	if out := gitOutputIn(t, dir, "log", "--format=%s", "main"); strings.Contains(out, "stage") {
		t.Errorf("stage work leaked into main:\n%s", out)
	}
}

func TestBranchPinnedAtStartSurvivesACheckoutMidRun(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)
	dir, app := repoOnFeatureBranch(t)

	runGitIn(t, dir, "checkout", "-q", "main") // someone switches the primary checkout mid-run
	if err := app.Create("1-0-execute"); err != nil {
		t.Fatal(err)
	}
	wt := WorktreePath(dir, "1-0-execute")
	if !fileExists(filepath.Join(wt, "feat.txt")) {
		t.Error("stage started from main, not the pinned feat/batch")
	}
	commitInWorktree(t, wt, "stage.txt", "stage\n")
	err := app.Merge("1-0-execute")
	if err == nil || !strings.Contains(err.Error(), "feat/batch") {
		t.Fatalf("Merge error = %v, want a refusal naming feat/batch", err)
	}
	if fileExists(filepath.Join(dir, "stage.txt")) {
		t.Error("stage work merged into main")
	}
}

func TestRebaseConflictLeavesTheStageWorktreeClean(t *testing.T) {
	t.Parallel()
	skipWorktreeIntegrationShort(t)
	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}
	app.PinIntegrationBranch()
	runGitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "base") // .gitignore for .worktrees is written by Create
	if err := app.Create("2-0-execute"); err != nil {
		t.Fatal(err)
	}
	wt := WorktreePath(dir, "2-0-execute")
	commitInWorktree(t, wt, "README.md", "func TestStage()\n")
	runGitIn(t, dir, "add", "-A")
	runGitIn(t, dir, "commit", "-q", "-m", "ignore worktrees")
	commitInWorktree(t, dir, "README.md", "func TestYours()\n") // the base moves meanwhile

	var conflict *MergeConflictError
	if err := app.Merge("2-0-execute"); !errors.As(err, &conflict) {
		t.Fatalf("Merge error = %v, want a MergeConflictError", err)
	}
	if st := gitOutputIn(t, wt, "status", "--porcelain"); st != "" {
		t.Errorf("worktree left mid-rebase:\n%s", st)
	}
	if got := gitOutputIn(t, wt, "log", "--format=%s", "-1"); got != "stage: README.md" {
		t.Errorf("stage commit lost, HEAD is %q", got)
	}
}
