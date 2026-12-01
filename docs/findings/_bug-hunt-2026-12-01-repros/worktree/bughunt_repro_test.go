package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Merge stashes dirty worktree changes, pops them back after rebase, then
// force-removes the worktree. The popped uncommitted changes are destroyed.
func TestReproMergeDestroysUncommittedChanges(t *testing.T) {
	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}
	if err := app.Create("dirty"); err != nil {
		t.Fatal(err)
	}
	wt := WorktreePath(dir, "dirty")
	writeFile(t, filepath.Join(wt, "feature.txt"), "committed")
	runGitIn(t, wt, "add", "feature.txt")
	runGitIn(t, wt, "commit", "-m", "feature")
	// Uncommitted edit to a tracked file.
	writeFile(t, filepath.Join(wt, "feature.txt"), "committed\nUNCOMMITTED WORK")

	if err := app.Merge("dirty"); err != nil {
		t.Fatalf("Merge returned error: %v", err)
	}
	stash := strings.TrimSpace(gitOutputIn(t, dir, "stash", "list"))
	rootContent, _ := os.ReadFile(filepath.Join(dir, "feature.txt"))
	if !strings.Contains(string(rootContent), "UNCOMMITTED WORK") && stash == "" && !fileExists(wt) {
		t.Fatalf("uncommitted change lost: worktree removed, not in root, stash empty")
	}
}

// When the worktree is dirty and the rebase conflicts, Merge aborts the rebase
// before checking for conflicts, so it returns a generic error instead of
// *MergeConflictError. The loop treats generic merge errors as terminal and
// force-cleans the worktree (loop/cook_merge.go handleMergeError).
func TestReproDirtyConflictNotTypedAsMergeConflict(t *testing.T) {
	dir := setupTestRepo(t)
	app := &App{Root: dir, Quiet: true}
	if err := app.Create("conf"); err != nil {
		t.Fatal(err)
	}
	wt := WorktreePath(dir, "conf")
	writeFile(t, filepath.Join(wt, "README.md"), "branch side")
	runGitIn(t, wt, "commit", "-am", "branch edit")
	writeFile(t, filepath.Join(dir, "README.md"), "main side")
	runGitIn(t, dir, "commit", "-am", "main edit")
	// Dirty the worktree so Merge takes the stash path.
	writeFile(t, filepath.Join(wt, "other.txt"), "x")
	runGitIn(t, wt, "add", "other.txt")

	err := app.Merge("conf")
	if err == nil {
		t.Fatal("expected merge error")
	}
	var conflict *MergeConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("rebase conflict returned untyped error %T: %v", err, err)
	}
}

// With no origin/HEAD and a default branch other than "main", git cherry
// fails, countUnmergedCommits swallows the error as 0, and a non-force
// Cleanup deletes a branch carrying unmerged commits with `branch -D`.
func TestReproCleanupWithoutForceDeletesUnmergedOnMasterRepo(t *testing.T) {
	dir := setupTestRepo(t)
	runGitIn(t, dir, "branch", "-M", "master")
	app := &App{Root: dir, Quiet: true} // as constructed by worktree.NewApp / loop
	if err := app.Create("work"); err != nil {
		t.Fatal(err)
	}
	wt := WorktreePath(dir, "work")
	writeFile(t, filepath.Join(wt, "precious.txt"), "unmerged")
	runGitIn(t, wt, "add", "precious.txt")
	runGitIn(t, wt, "commit", "-m", "precious")

	err := app.Cleanup("work") // no Force
	if err == nil && !app.branchExists("work") {
		t.Fatalf("non-force Cleanup deleted branch 'work' with an unmerged commit")
	}
}

// The PreToolUse hook regexes only match `git worktree` with nothing between
// the two words, and `cd .worktrees/` only at the start of the command, so the
// exact patterns the brain warns about pass the hook.
func TestReproHookBypasses(t *testing.T) {
	for _, cmd := range []string{
		"git -C /repo worktree remove /repo/.worktrees/x",
		"git --no-pager worktree prune",
		"pwd && cd .worktrees/x",
	} {
		if d := CheckCommandWithContext(cmd, HookContext{}); d == nil {
			t.Errorf("hook allowed %q", cmd)
		}
	}
	ctx := HookContext{Cook: true, InPrimaryCheckout: true}
	if d := CheckCommandWithContext("cd src && git commit -am wip", ctx); d == nil {
		t.Errorf("cook write from primary checkout allowed after a leading cd")
	}
}

// Create appends ".worktrees/" to .gitignore without ensuring the existing
// file ends with a newline, corrupting the last rule.
func TestReproCreateCorruptsGitignoreWithoutTrailingNewline(t *testing.T) {
	dir := setupTestRepo(t)
	writeFile(t, filepath.Join(dir, ".gitignore"), "node_modules")
	runGitIn(t, dir, "add", ".gitignore")
	runGitIn(t, dir, "commit", "-m", "ignore")
	app := &App{Root: dir, Quiet: true}
	if err := app.Create("gi"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	for _, line := range strings.Split(string(data), "\n") {
		if line == "node_modules" {
			return
		}
	}
	t.Fatalf(".gitignore rule corrupted: %q", string(data))
}
