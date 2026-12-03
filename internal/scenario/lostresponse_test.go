package scenario

import (
	"context"
	"testing"
)

func TestTutorialSendsOneConfirmedOrder(t *testing.T) {
	result, err := VerifyTutorial(context.Background(), 42)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Passed || result.Requests != 1 || result.Shipments != 1 {
		t.Fatalf("tutorial result = %+v", result)
	}
}

func TestLostResponseStableRetry(t *testing.T) {
	result, err := VerifyLostResponse(context.Background(), 42, "stable-retry", "")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Passed || result.Requests != 2 || result.Receipts != 1 || result.Shipments != 1 {
		t.Fatalf("result = %+v", result)
	}
	if len(result.Deliveries) != 1 || result.Deliveries[0].Attempts != 2 {
		t.Fatalf("deliveries = %+v", result.Deliveries)
	}
}

func TestLostResponseFreshEventShowsDomainFailure(t *testing.T) {
	result, err := VerifyLostResponse(context.Background(), 42, "fresh-event", "")
	if err != nil {
		t.Fatal(err)
	}
	if result.Passed {
		t.Fatal("fresh event path should fail the one-effect objective")
	}
	if result.Shipments != 2 || result.Receipts != 2 || len(result.Deliveries) != 2 {
		t.Fatalf("result = %+v", result)
	}
}
