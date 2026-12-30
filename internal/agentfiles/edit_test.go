package agentfiles

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

func TestReplaceTextPreservesVersionAndPermissions(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "code.txt")
	if err := os.WriteFile(name, []byte("before"), 0640); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := ReplaceText(root, "code.txt", "after", TextHash("wrong")); err == nil {
		t.Fatal("stale edit accepted")
	}
	if err := ReplaceText(root, "../outside", "bad", TextHash("before")); err == nil {
		t.Fatal("escaped root")
	}
	if err := ReplaceText(root, "missing", "bad", TextHash("before")); err == nil {
		t.Fatal("created missing file")
	}
	if err := ReplaceText(root, "code.txt", "after", TextHash("before")); err != nil {
		t.Fatal(err)
	}
	bytes, _ := os.ReadFile(name)
	info, _ := os.Stat(name)
	if string(bytes) != "after" || (runtime.GOOS != "windows" && info.Mode().Perm() != 0640) {
		t.Fatalf("content or permissions changed: %q %v", bytes, info.Mode())
	}
	if err := ReplaceText(root, "code.txt", "stale", TextHash("before")); err == nil {
		t.Fatal("overwrote another edit")
	}
	if err := os.Symlink("code.txt", filepath.Join(dir, "link")); err == nil {
		if err := ReplaceText(root, "link", "bad", TextHash("after")); err == nil {
			t.Fatal("edited a symlink")
		}
	}
}
func TestConcurrentEditsRejectStaleReads(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "code"), []byte("original"), 0600)
	root, _ := os.OpenRoot(dir)
	defer root.Close()
	var wg sync.WaitGroup
	var success atomic.Int32
	for _, content := range []string{"first", "second"} {
		wg.Go(func() {
			if ReplaceText(root, "code", content, TextHash("original")) == nil {
				success.Add(1)
			}
		})
	}
	wg.Wait()
	if success.Load() != 1 {
		t.Fatalf("expected one successful edit, got %d", success.Load())
	}
}
