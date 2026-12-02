package scenario

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/jason3012/webhook-simulator/internal/delivery"
	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
)

func BenchmarkHealthyTraffic(b *testing.B) {
	for _, workers := range []int{1, 2, 4} {
		b.Run(fmt.Sprintf("workers_%d", workers), func(b *testing.B) {
			benchmarkDrain(b, 100, workers, false)
		})
	}
}

func BenchmarkOutageBacklog1000(b *testing.B) {
	benchmarkDrain(b, 1000, 4, false)
}

func BenchmarkSlowDestinationShared(b *testing.B) {
	benchmarkDrain(b, 200, 2, true)
}

func benchmarkDrain(b *testing.B, events, destinations int, slowShared bool) {
	b.Helper()
	ctx := context.Background()
	root := b.TempDir()
	b.ReportMetric(float64(events), "deliveries/op")
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		db, err := sqlitestore.Open(filepath.Join(root, fmt.Sprintf("run-%d.db", iteration)))
		if err != nil {
			b.Fatal(err)
		}
		for index := 0; index < events; index++ {
			destination := index % destinations
			if slowShared && index%2 == 0 {
				destination = 0
			}
			id := fmt.Sprintf("destination-%d", destination)
			if _, err := sqlitestore.Publish(ctx, db, fmt.Sprintf("event-%d", index), `{}`, id, "fixture://"+id, 0, 3); err != nil {
				db.Close()
				b.Fatal(err)
			}
		}
		for {
			claim, err := sqlitestore.ClaimNext(ctx, db, "benchmark-worker", 0, 5)
			if errors.Is(err, delivery.ErrNoEligibleDelivery) {
				break
			}
			if err != nil {
				db.Close()
				b.Fatal(err)
			}
			if err := sqlitestore.Complete(ctx, db, claim, 0, 204, nil); err != nil {
				db.Close()
				b.Fatal(err)
			}
		}
		if err := db.Close(); err != nil {
			b.Fatal(err)
		}
	}
}
