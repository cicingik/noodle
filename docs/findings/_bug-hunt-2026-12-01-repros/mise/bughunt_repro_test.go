package mise

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/poteto/noodle/config"
)

// A single loop-events.ndjson line over bufio.Scanner's 64 KiB default stops
// the scan silently; every later event (and later schedule.completed
// watermarks) is dropped, so mise reports stale events forever.
func TestReproRecentEventsStopAtLongLine(t *testing.T) {
	dir := t.TempDir()
	long := strings.Repeat("x", 70*1024)
	lines := []string{
		`{"seq":1,"type":"schedule.completed","at":"2026-01-01T00:00:00Z"}`,
		`{"seq":2,"type":"stage.completed","at":"2026-01-01T00:00:01Z","payload":{"order_id":"old"}}`,
		fmt.Sprintf(`{"seq":3,"type":"stage.failed","at":"2026-01-01T00:00:02Z","payload":{"order_id":"big","reason":"%s"}}`, long),
		`{"seq":4,"type":"schedule.completed","at":"2026-01-01T00:00:03Z"}`,
		`{"seq":5,"type":"order.completed","at":"2026-01-01T00:00:04Z","payload":{"order_id":"new"}}`,
	}
	if err := os.WriteFile(filepath.Join(dir, "loop-events.ndjson"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := readRecentEvents(dir)
	if len(got) != 1 || got[0].Seq != 5 {
		t.Fatalf("want only seq 5 after watermark 4, got %+v", got)
	}
}

// isMissingSyncScriptError matches " not found" anywhere in the error, which
// includes the sync script's own stderr. A sync script that fails for any
// reason mentioning "not found" is reported as "script missing" and yields
// an empty backlog with no error.
func TestReproSyncFailureMaskedAsMissingScript(t *testing.T) {
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, ".noodle"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultConfig()
	cfg.Adapters = map[string]config.AdapterConfig{
		"backlog": {Scripts: map[string]string{
			"sync": "echo 'GraphQL: Could not resolve to a Repository: repo not found' >&2; exit 1",
		}},
	}
	_, warnings, _, err := NewBuilder(projectDir, cfg).Build(context.Background(), ActiveSummary{}, nil)
	if err == nil {
		t.Fatalf("sync script failure swallowed; warnings=%q", warnings)
	}
}
