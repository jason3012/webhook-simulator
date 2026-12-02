package sqlitestore

import (
	"context"
	"path/filepath"
	"testing"
)

func TestEmbeddedMigrationAndWrite(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "spike.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := WriteProbe(ctx, db, "one"); err != nil {
		t.Fatal(err)
	}
	count, err := CountProbeWrites(ctx, db)
	if err != nil || count != 1 {
		t.Fatalf("count = %d, err = %v", count, err)
	}
	version, err := SQLiteVersion(ctx, db)
	if err != nil || version == "" {
		t.Fatalf("version = %q, err = %v", version, err)
	}
}
