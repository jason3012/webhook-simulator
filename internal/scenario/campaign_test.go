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
