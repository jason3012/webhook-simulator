package spike

import (
	"context"
	"testing"
)

func TestResponseLossCommitsBeforeAbort(t *testing.T) {
	result, err := ResponseLoss(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Passed || result.Committed != 1 || !result.TransportError {
		t.Fatalf("unexpected result: %+v", result)
	}
}
