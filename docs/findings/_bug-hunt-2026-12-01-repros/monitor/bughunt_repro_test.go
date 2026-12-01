//go:build !windows

package monitor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func bhWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A sprites session whose agent runs a tool with no output for >60s loses its
// heartbeat; the monitor writes status "exited", which the loop maps to
// StageResultCompleted and then ForceKills the still-running session.
func TestBughuntSilentSpritesSessionMarkedExited(t *testing.T) {
	runtimeDir := t.TempDir()
	dir := filepath.Join(runtimeDir, "sessions", "sprite-1")
	now := time.Now().UTC()
	bhWrite(t, filepath.Join(dir, "spawn.json"), `{"runtime":"sprites","provider":"claude","skill":"execute"}`)
	bhWrite(t, filepath.Join(dir, "canonical.ndjson"), fmt.Sprintf(
		`{"type":"init","message":"session started","timestamp":%q}
{"type":"action","message":"Bash go test ./...","timestamp":%q}
`, now.Add(-90*time.Second).Format(time.RFC3339Nano), now.Add(-61*time.Second).Format(time.RFC3339Nano)))
	bhWrite(t, filepath.Join(dir, "heartbeat.json"), fmt.Sprintf(`{"timestamp":%q,"ttl_seconds":30}`,
		now.Add(-61*time.Second).Format(time.RFC3339Nano)))

	m := NewMonitor(runtimeDir)
	metas, err := m.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if metas[0].Status != SessionStatusRunning {
		t.Fatalf("status = %q for a session mid-tool-call (no result, last event 61s ago); want running", metas[0].Status)
	}
}

// The monitor signals whatever process currently holds the PID in
// process.json for any session whose canonical log has a result, with no
// check that the PID still belongs to that session (no start-time check),
// and keeps doing so for every historical session dir on every pass.
// Here the "session" finished long ago and its PID now belongs to an
// unrelated process.
func TestBughuntMonitorKillsUnrelatedProcessHoldingStalePID(t *testing.T) {
	unrelated := exec.Command("sleep", "30")
	unrelated.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := unrelated.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- unrelated.Wait() }()
	t.Cleanup(func() { _ = unrelated.Process.Kill() })

	runtimeDir := t.TempDir()
	dir := filepath.Join(runtimeDir, "sessions", "old-session")
	bhWrite(t, filepath.Join(dir, "process.json"), fmt.Sprintf(
		`{"pid":%d,"session_id":"old-session","started_at":"2025-01-01T00:00:00Z"}`, unrelated.Process.Pid))
	bhWrite(t, filepath.Join(dir, "canonical.ndjson"),
		`{"type":"init","message":"session started","timestamp":"2025-01-01T00:00:00Z"}
{"type":"result","message":"turn complete","timestamp":"2025-01-01T00:05:00Z"}
`)
	bhWrite(t, filepath.Join(dir, "meta.json"), `{"session_id":"old-session","status":"exited"}`)

	if _, err := NewMonitor(runtimeDir).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-exited:
		t.Fatalf("unrelated process (started 2025 session long gone) was signalled by monitor: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
}

// claims.Completed latches on the first result event. A live steerable Claude
// session that finished turn 1 and is now working on a steered turn 2 is
// treated as terminal and SIGTERMed on the next pass.
func TestBughuntMonitorKillsSessionWorkingOnSecondTurn(t *testing.T) {
	agent := exec.Command("sleep", "30")
	agent.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := agent.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- agent.Wait() }()
	t.Cleanup(func() { _ = agent.Process.Kill() })

	runtimeDir := t.TempDir()
	dir := filepath.Join(runtimeDir, "sessions", "cook-1")
	now := time.Now().UTC()
	ts := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339Nano) }
	bhWrite(t, filepath.Join(dir, "process.json"), fmt.Sprintf(`{"pid":%d,"session_id":"cook-1"}`, agent.Process.Pid))
	bhWrite(t, filepath.Join(dir, "spawn.json"), `{"runtime":"process","provider":"claude","skill":"execute"}`)
	bhWrite(t, filepath.Join(dir, "canonical.ndjson"), fmt.Sprintf(
		`{"type":"init","message":"session started","timestamp":%q}
{"type":"result","message":"turn complete","timestamp":%q}
{"type":"action","message":"user:also fix the flaky test","timestamp":%q}
{"type":"action","message":"Edit loop.go","timestamp":%q}
`, ts(-60*time.Second), ts(-30*time.Second), ts(-29*time.Second), ts(-1*time.Second)))

	metas, err := NewMonitor(runtimeDir).RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-exited:
		t.Fatalf("live session on turn 2 was signalled (meta status %q): %v", metas[0].Status, err)
	case <-time.After(500 * time.Millisecond):
	}
}

// A single truncated line in one session's canonical.ndjson (e.g. noodle
// killed mid-write) makes RunOnce return an error before writing meta for any
// later session, on every pass, forever.
func TestBughuntOneCorruptCanonicalLogBlocksAllSessions(t *testing.T) {
	runtimeDir := t.TempDir()
	bhWrite(t, filepath.Join(runtimeDir, "sessions", "a-corrupt", "canonical.ndjson"),
		`{"type":"init","message":"session started","timestamp":"2026-01-01T00:00:00Z"}
{"type":"action","message":"Bash go te`)
	bhWrite(t, filepath.Join(runtimeDir, "sessions", "b-healthy", "canonical.ndjson"),
		`{"type":"result","message":"turn complete","timestamp":"2026-01-01T00:00:00Z"}
`)
	_, err := NewMonitor(runtimeDir).RunOnce(context.Background())
	_, statErr := os.Stat(filepath.Join(runtimeDir, "sessions", "b-healthy", "meta.json"))
	if err != nil || statErr != nil {
		t.Fatalf("RunOnce err = %v; healthy session meta stat err = %v", err, statErr)
	}
}
