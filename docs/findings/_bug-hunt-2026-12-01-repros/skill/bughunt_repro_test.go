package skill

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// ParseFrontmatter finds the closing delimiter with bytes.Index, so any "---"
// inside a YAML value ends the block early. Fields after it are silently
// dropped and the skill stops being a task type.
func TestReproFrontmatterDashesInValueDropSchedule(t *testing.T) {
	content := []byte("---\n" +
		"name: deploy\n" +
		"description: Ship builds --- staging first, then prod\n" +
		"schedule: When a release is tagged\n" +
		"---\n\n# Deploy\nBody text.\n")
	fm, body, err := ParseFrontmatter(content)
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	if fm.Schedule == "" || !fm.IsTaskType() {
		t.Fatalf("schedule dropped: %+v; body starts %q", fm, strings.SplitN(string(body), "\n", 2)[0])
	}
}

// When a configured skill path is missing at startup, the watcher watches the
// nearest existing parent. Creating the path adds a watch only on the first
// new directory level, never on the skill root, so skills added afterwards
// never trigger a registry rebuild.
func TestReproWatcherMissesSkillsAddedAfterPathCreated(t *testing.T) {
	root := t.TempDir()
	skillsPath := filepath.Join(root, ".agents", "skills")
	var count atomic.Int32
	sw, err := NewSkillWatcher([]string{skillsPath}, func() { count.Add(1) })
	if err != nil {
		t.Fatal(err)
	}
	defer sw.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go sw.Run(ctx)

	if err := os.MkdirAll(skillsPath, 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(700 * time.Millisecond)
	before := count.Load()

	skillDir := filepath.Join(skillsPath, "deploy")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: deploy\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if count.Load() == before {
		t.Fatalf("no rebuild callback after adding a skill (callbacks before=%d after=%d)", before, count.Load())
	}
}
