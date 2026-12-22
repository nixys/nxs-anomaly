package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadEventConfinesPathsToQueue(t *testing.T) {
	dir := t.TempDir()
	queue := filepath.Join(dir, "queue")
	if err := os.MkdirAll(filepath.Join(queue, "pending"), 0700); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(dir, "outside.json")
	for _, path := range []string{outside, filepath.Join(queue, "pending", "event.json")} {
		if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(queue)
	raw, err := readEvent("pending/event.json")
	if err != nil || string(raw) != "{}" {
		t.Fatalf("read queued event: %q, %v", raw, err)
	}
	for _, name := range []string{"../outside.json", outside} {
		if _, err := readEvent(name); err == nil {
			t.Errorf("allowed path outside queue: %s", name)
		}
	}
	if err := os.Symlink("../outside.json", "link.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := readEvent("link.json"); err == nil {
		t.Error("followed symlink outside queue")
	}
}
