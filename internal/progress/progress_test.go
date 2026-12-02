package progress

import (
	"path/filepath"
	"testing"
)

func TestAtomicVersionedProgress(t *testing.T) {
	path := filepath.Join(t.TempDir(), "campaign", "progress.json")
	if err := MarkComplete(path, "lost-response"); err != nil {
		t.Fatal(err)
	}
	if err := MarkComplete(path, "lost-response"); err != nil {
		t.Fatal(err)
	}
	progress, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if progress.SchemaVersion != 1 || len(progress.Completed) != 1 {
		t.Fatalf("progress = %+v", progress)
	}
}
