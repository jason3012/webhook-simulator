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
	DropResponse bool  `json:"drop_response"`
}

func VerifySandbox(ctx context.Context, config SandboxConfig) (Verification, error) {
	if config.Events < 1 || config.Events > 100 {
		return Verification{}, fmt.Errorf("events must be between 1 and 100")
	}
	if config.Destinations < 1 || config.Destinations > 3 {
		return Verification{}, fmt.Errorf("destinations must be between 1 and 3")
	}
	runtime, err := startRun("", config.DropResponse)
	if err != nil {
		return Verification{}, err
	}
	defer runtime.close()
	db := runtime.sender
	baseURL := "http://" + runtime.listener.Addr().String()
	var pending []string
	for eventIndex := 0; eventIndex < config.Events; eventIndex++ {
		destinations := make([]sqlitestore.Destination, 0, config.Destinations)
		for destinationIndex := 0; destinationIndex < config.Destinations; destinationIndex++ {
			id := fmt.Sprintf("fixture-%d", destinationIndex+1)
			destinations = append(destinations, sqlitestore.Destination{ID: id, Route: baseURL + "/" + id})
		}
		ids, err := sqlitestore.PublishMany(ctx, db,
			fmt.Sprintf("sandbox-%d-%03d", config.Seed, eventIndex), `{}`, destinations, 0, 3)
		if err != nil {
			return Verification{}, err
		}
		pending = append(pending, ids...)
	}
	for _, tick := range []int64{0, 1, 3} {
		var retries []string
		for _, id := range pending {
			snapshot, err := runtime.attempt(ctx, id, tick)
			if err != nil {
				return Verification{}, err
			}
			if snapshot.Status == delivery.RetryWait {
				retries = append(retries, id)
			}
		}
		pending = retries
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
	requests, receipts, shipments, err := sqlitestore.ReceiverCounts(ctx, runtime.receiver)
	if err != nil {
		return Verification{}, err
	}
	expectedRequests := expected
	if config.DropResponse {
		expectedRequests *= 2
	}
	assertions := []Assertion{
		assert("bounded deliveries created", expected, len(snapshots)),
		assert("all sandbox deliveries accountable", expected, delivered),
		assert("physical requests", expectedRequests, requests),
		assert("unique receipts", expected, receipts),
		assert("unique shipments", expected, shipments),
	}
	result := previewResult("sandbox", config.Seed, snapshots, assertions)
	result.Path = "healthy"
	if config.DropResponse {
		result.Path = "lost-response"
	}
	result.Requests, result.Receipts, result.Shipments = requests, receipts, shipments
	return result, nil
}
