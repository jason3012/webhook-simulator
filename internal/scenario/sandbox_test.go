package scenario

import (
	"context"
	"testing"
)

func TestSandboxBoundsAndInvariants(t *testing.T) {
	result, err := VerifySandbox(context.Background(), SandboxConfig{Seed: 42, Events: 4, Destinations: 3, DropResponse: true})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Passed || len(result.Deliveries) != 12 || result.Requests != 24 || result.Shipments != 12 {
		t.Fatalf("result = %+v", result)
	}
	for _, config := range []SandboxConfig{{Seed: 1, Events: 0, Destinations: 1}, {Seed: 1, Events: 1, Destinations: 4}} {
		if _, err := VerifySandbox(context.Background(), config); err == nil {
			t.Fatalf("config %+v should be rejected", config)
		}
	}
}
