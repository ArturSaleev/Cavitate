package projectfiles

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWorkspacePreservesUnknownFieldsAndReadsFiles(t *testing.T) {
	root := t.TempDir()
	store := New(root)
	original := `{"agents":[{"id":"main","name":"Main","settings":{"prompt":"Original","soul":"Soul","futureSetting":{"keep":true}},"futureAgent":42}],"futureWorkspace":{"keep":[1,2]}}`
	ref, err := store.Put("agent_workspaces", "state", "5", "", "5", original)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Get("agent_workspaces", "state", ref)
	if err != nil {
		t.Fatal(err)
	}
	var before, after any
	json.Unmarshal([]byte(original), &before)
	json.Unmarshal([]byte(got), &after)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("unknown fields lost: %s", got)
	}
	folder := filepath.Dir(filepath.Join(root, strings.TrimPrefix(ref, Prefix)))
	promptPath := filepath.Join(folder, "agents", "main", "PROMPT.md")
	if err = os.WriteFile(promptPath, []byte("Edited on disk"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err = store.Get("agent_workspaces", "state", ref)
	if err != nil || !strings.Contains(got, "Edited on disk") {
		t.Fatal("prompt file is not the source", err)
	}
	if err = os.WriteFile(filepath.Join(folder, "agents", "main", "settings.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Get("agent_workspaces", "state", ref); err == nil {
		t.Fatal("corrupt settings were ignored")
	}
}
func TestReferenceIsolationAndLiteralContent(t *testing.T) {
	root := t.TempDir()
	store := New(root)
	literal := Prefix + "projects/other/secret.json"
	ref, err := store.Put("projects", "prompt", "1", "", "1", literal)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.Get("projects", "prompt", ref)
	if err != nil || got != literal {
		t.Fatal("literal content was treated as a server reference", err)
	}
	for _, name := range []string{"../secret", "projects/../../secret", "/etc/passwd", "projects/..\\..\\secret"} {
		if _, err = store.Get("projects", "prompt", Prefix+name); err == nil {
			t.Fatal("unsafe path accepted", name)
		}
	}
	outside := t.TempDir()
	if err = os.Symlink(outside, filepath.Join(root, "projects", "escape")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if _, err = store.Put("projects", "prompt", "escape", "", "escape", "text"); err == nil {
		t.Fatal("write escaped data root through symlink")
	}
}
