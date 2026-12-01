package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The loop implements add-stage and park-review (loop/control.go dispatch),
// the scheduler prompt tells agents to use them (loop/schedule.go), and the UI
// ControlCommand type includes them, but the only ingress rejects them.
func TestBugHuntControlRejectsLoopSupportedActions(t *testing.T) {
	s, _ := testServer(t)
	for _, body := range []string{
		`{"action":"add-stage","order_id":"o1","task_key":"execute"}`,
		`{"action":"park-review","order_id":"o1","prompt":"needs human"}`,
	} {
		req := httptest.NewRequest("POST", "/api/control", strings.NewReader(body))
		w := httptest.NewRecorder()
		s.httpServer.Handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("POST %s => %d %q; loop supports this action", body, w.Code, strings.TrimSpace(w.Body.String()))
		}
	}
}

// Session ID from the URL path is joined into a filesystem path unchecked.
func TestBugHuntSessionEventsPathTraversal(t *testing.T) {
	s, dir := testServer(t)
	// A file outside <runtime>/sessions/.
	outside := filepath.Join(dir, "secret")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"action","session_id":"x","timestamp":"2026-01-01T00:00:00Z","payload":{"tool":"Bash","summary":"TOP-SECRET"}}` + "\n"
	if err := os.WriteFile(filepath.Join(outside, "events.ndjson"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/sessions/..%2Fsecret/events", nil)
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code == http.StatusOK && strings.Contains(w.Body.String(), "TOP-SECRET") {
		t.Fatalf("read file outside sessions dir via id=\"../secret\": %s", strings.TrimSpace(w.Body.String()))
	}
}

// One torn line (e.g. writer killed mid-append, next append lands after it)
// makes the whole session history unreadable, permanently.
func TestBugHuntSessionEventsTornLinePoisonsLog(t *testing.T) {
	s, dir := testServer(t)
	sessDir := filepath.Join(dir, "sessions", "s1")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	good := `{"type":"action","session_id":"s1","timestamp":"2026-01-01T00:00:00Z","payload":{"tool":"Bash","summary":"ok"}}`
	torn := `{"type":"action","session_id":"s1","timest`
	data := good + "\n" + torn + good + "\n" + good + "\n"
	if err := os.WriteFile(filepath.Join(sessDir, "events.ndjson"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/sessions/s1/events", nil)
	w := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("one torn line => %d %q; the 2 intact events are unreachable", w.Code, strings.TrimSpace(w.Body.String()))
	}
}
