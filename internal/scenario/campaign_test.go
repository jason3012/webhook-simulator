package scenario

import (
	"context"
	"testing"
)

func TestAllCampaignCanonicalAndLosingRoutes(t *testing.T) {
	for _, incident := range CampaignIncidents {
		t.Run(incident+"/canonical", func(t *testing.T) {
			result, err := VerifyCampaign(context.Background(), incident, 42, "canonical")
			if err != nil {
				t.Fatal(err)
			}
			if !result.Passed {
				t.Fatalf("canonical route failed: %+v", result)
			}
		})
		t.Run(incident+"/losing", func(t *testing.T) {
			result, err := VerifyCampaign(context.Background(), incident, 42, "losing")
			if err != nil {
				t.Fatal(err)
			}
			if result.Passed {
				t.Fatalf("losing route passed: %+v", result)
			}
		})
	}
}

func TestRouteIncidentsObserveReceiverActivity(t *testing.T) {
	for _, test := range []struct {
		incident, path      string
		requests, shipments int
	}{
		{"receiver-offline", "canonical", 3, 1},
		{"receiver-offline", "losing", 2, 0},
		{"broken-destination", "canonical", 2, 1},
		{"broken-destination", "losing", 1, 0},
		{"partial-fanout", "canonical", 3, 2},
		{"partial-fanout", "losing", 2, 1},
		{"receiver-offline", "connection-refused", 1, 1},
		{"worker-crash", "canonical", 1, 1},
		{"worker-crash", "losing", 0, 0},
		{"stale-worker", "canonical", 2, 1},
		{"stale-worker", "losing", 1, 0},
		{"replay-race", "canonical", 1, 1},
		{"replay-race", "losing", 2, 2},
		{"rate-limit", "canonical", 2, 1},
		{"rate-limit", "losing", 1, 0},
		{"slow-destination", "canonical", 2, 2},
		{"slow-destination", "losing", 1, 1},
		{"poisonous-event", "canonical", 2, 1},
		{"poisonous-event", "losing", 1, 0},
		{"ordered-state", "canonical", 3, 2},
		{"ordered-state", "losing", 1, 0},
		{"retry-storm", "canonical", 11, 6},
		{"retry-storm", "losing", 10, 5},
	} {
		t.Run(test.incident+"/"+test.path, func(t *testing.T) {
			result, err := VerifyCampaign(context.Background(), test.incident, 42, test.path)
			if err != nil {
				t.Fatal(err)
			}
			if result.Requests != test.requests || result.Shipments != test.shipments || result.Receipts != test.shipments {
				t.Fatalf("receiver evidence = %d requests, %d receipts, %d shipments; want %d requests and %d effects",
					result.Requests, result.Receipts, result.Shipments, test.requests, test.shipments)
			}
		})
	}
}
