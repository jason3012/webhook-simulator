package scenario

import (
	"context"
	"fmt"

	"github.com/jason3012/webhook-simulator/internal/delivery"
	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
)

type SandboxConfig struct {
	Seed         int64 `json:"seed"`
	Events       int   `json:"events"`
	Destinations int   `json:"destinations"`
}

func VerifySandbox(ctx context.Context, config SandboxConfig) (Verification, error) {
	if config.Events < 1 || config.Events > 100 {
		return Verification{}, fmt.Errorf("events must be between 1 and 100")
	}
	if config.Destinations < 1 || config.Destinations > 3 {
		return Verification{}, fmt.Errorf("destinations must be between 1 and 3")
	}
	db, cleanup, err := campaignDB()
	if err != nil {
		return Verification{}, err
	}
	defer cleanup()
	for eventIndex := 0; eventIndex < config.Events; eventIndex++ {
		destinations := make([]sqlitestore.Destination, 0, config.Destinations)
		for destinationIndex := 0; destinationIndex < config.Destinations; destinationIndex++ {
			id := fmt.Sprintf("fixture-%d", destinationIndex+1)
			destinations = append(destinations, sqlitestore.Destination{ID: id, Route: "fixture://" + id})
		}
		if _, err := sqlitestore.PublishMany(ctx, db,
			fmt.Sprintf("sandbox-%d-%03d", config.Seed, eventIndex), `{}`, destinations, 0, 3); err != nil {
			return Verification{}, err
		}
	}
	for {
		claim, err := sqlitestore.ClaimNext(ctx, db, "sandbox-worker", 0, 5)
		if err == delivery.ErrNoEligibleDelivery {
			break
		}
		if err != nil {
			return Verification{}, err
		}
		if err := sqlitestore.Complete(ctx, db, claim, 0, 204, nil); err != nil {
			return Verification{}, err
		}
	}
	snapshots, err := sqlitestore.ListSnapshots(ctx, db)
	if err != nil {
		return Verification{}, err
	}
	delivered := 0
	for _, snapshot := range snapshots {
		delivered += boolInt(snapshot.Status == delivery.Delivered)
	}
	expected := config.Events * config.Destinations
	assertions := []Assertion{
		assert("bounded deliveries created", expected, len(snapshots)),
		assert("all sandbox deliveries accountable", expected, delivered),
	}
	return previewResult("sandbox", config.Seed, snapshots, assertions), nil
}
