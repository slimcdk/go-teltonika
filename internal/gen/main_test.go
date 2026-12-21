package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestModuleRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/m\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(root, "rms", "deeper")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{root, sub} {
		got, err := moduleRoot(dir)
		if err != nil || got != root {
			t.Errorf("moduleRoot(%q) = %q, %v; want %q", dir, got, err, root)
		}
	}
}

func TestTheLockChangesOnlyWithTheDocument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spec.lock")
	if err := writeLock(path, Lock{SHA256: "aaa", LastModified: "Wed, 16 Dec 2026 10:40:22 GMT"}); err != nil {
		t.Fatal(err)
	}
	same := keepRecordedTime(path, Lock{SHA256: "aaa", LastModified: "Wed, 16 Dec 2026 10:41:26 GMT"})
	if same.LastModified != "Wed, 16 Dec 2026 10:40:22 GMT" {
		t.Errorf("same document: LastModified = %q, want the recorded one", same.LastModified)
	}
	changed := keepRecordedTime(path, Lock{SHA256: "bbb", LastModified: "Thu, 17 Dec 2026 08:00:00 GMT"})
	if changed.LastModified != "Thu, 17 Dec 2026 08:00:00 GMT" {
		t.Errorf("new document: LastModified = %q, want the new one", changed.LastModified)
	}
	if first := keepRecordedTime(filepath.Join(t.TempDir(), "none.lock"), Lock{SHA256: "ccc", LastModified: "x"}); first.LastModified != "x" {
		t.Errorf("no lock yet: LastModified = %q", first.LastModified)
	}
}
