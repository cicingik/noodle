package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runWithStdio(t *testing.T, stdin string, fn func() error) string {
	t.Helper()
	inR, inW, _ := os.Pipe()
	outR, outW, _ := os.Pipe()
	oldIn, oldOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = inR, outW
	_, _ = inW.WriteString(stdin)
	inW.Close()
	err := fn()
	outW.Close()
	os.Stdin, os.Stdout = oldIn, oldOut
	if err != nil {
		t.Fatalf("command failed: %v", err)
	}
	var b strings.Builder
	sc := bufio.NewScanner(outR)
	for sc.Scan() {
		b.WriteString(sc.Text() + "\n")
	}
	return b.String()
}

// backlog-add with an existing, non-last section appends the todo at the end
// of the file, so it lands under the last section instead.
func TestReproBacklogAddIgnoresExistingSection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "todos.md")
	seed := "# Todos\n\n<!-- next-id: 3 -->\n\n## Inbox\n\n1. [ ] first\n\n## Later\n\n2. [ ] second\n"
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NOODLE_TODOS_FILE", path)
	runWithStdio(t, `{"title":"new inbox item","section":"Inbox"}`, backlogAdd)

	out := runWithStdio(t, "", backlogSync)
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		var item map[string]any
		_ = json.Unmarshal([]byte(line), &item)
		if item["id"] == "3" && item["section"] != "Inbox" {
			t.Fatalf("todo added to section Inbox synced with section %v", item["section"])
		}
	}
}

// backlog-sync treats any "#<word>" as a tag and strips it from the title,
// so issue references like "#123" vanish from the todo text.
func TestReproBacklogSyncStripsIssueNumbersFromTitle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "todos.md")
	if err := os.WriteFile(path, []byte("1. [ ] Fix crash reported in #123\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NOODLE_TODOS_FILE", path)
	out := runWithStdio(t, "", backlogSync)
	var item map[string]any
	_ = json.Unmarshal([]byte(strings.TrimSpace(out)), &item)
	if !strings.Contains(item["title"].(string), "123") {
		t.Fatalf("title lost issue reference: %q (tags=%v)", item["title"], item["tags"])
	}
}
