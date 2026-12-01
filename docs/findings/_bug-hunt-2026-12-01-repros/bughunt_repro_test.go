package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// `noodle worktree hook` is the PreToolUse safety hook. Root PersistentPreRunE
// loads .noodle.toml for every subcommand, so a TOML syntax error makes the
// hook exit 1 before it reads the payload. Claude Code treats a non-2 exit as
// a non-blocking hook error, so raw `git worktree remove` is allowed.
func TestReproBrokenConfigDisablesWorktreeHook(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".noodle.toml"), []byte("mode = \"auto\"\n[routing\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	called := false
	orig := runWorktreeHook
	runWorktreeHook = func(r io.Reader, w io.Writer) error { called = true; return nil }
	defer func() { runWorktreeHook = orig }()

	cmd := NewRootCmd()
	cmd.SetArgs([]string{"--project-dir", dir, "worktree", "hook"})
	err := cmd.Execute()
	if !called {
		t.Fatalf("worktree hook never ran; command error: %v", err)
	}
}
