package scenario

import (
	"context"
	"testing"
)

func TestPreviewIncidents(t *testing.T) {
	for _, incident := range []string{"stale-worker", "rate-limit", "partial-fanout"} {
		t.Run(incident, func(t *testing.T) {
			result, err := VerifyPreview(context.Background(), incident, 42)
			if err != nil {
				t.Fatal(err)
			}
			if !result.Passed {
				t.Fatalf("result = %+v", result)
			}
		})
	}
}
