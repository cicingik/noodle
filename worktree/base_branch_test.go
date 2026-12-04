package worktree

import (
	"os/exec"
	"testing"
)

func gitInit(t *testing.T, branch string) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", branch)
	return dir
}

func TestIntegrationBranchWithoutRemoteIsTheCheckedOutBranch(t *testing.T) {
	dir := gitInit(t, "master")
	if got := (&App{Root: dir}).integrationBranch(); got != "master" {
		t.Fatalf("integrationBranch = %q, want master", got)
	}
}

func TestHasNoCommits(t *testing.T) {
	dir := gitInit(t, "main")
	if !HasNoCommits(dir) {
		t.Fatal("fresh repo: HasNoCommits = false, want true")
	}
	if out, err := exec.Command("git", "-C", dir, "-c", "user.name=t", "-c", "user.email=t@t",
		"commit", "-q", "--allow-empty", "-m", "init").CombinedOutput(); err != nil {
		t.Fatalf("commit: %v\n%s", err, out)
	}
	if HasNoCommits(dir) {
		t.Fatal("after a commit: HasNoCommits = true, want false")
	}
	if HasNoCommits(t.TempDir()) {
		t.Fatal("outside git: HasNoCommits = true, want false (Noodle runs without worktrees there)")
	}
}
