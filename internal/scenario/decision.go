package scenario

import (
	"context"

	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
)

type decisionKey struct{}
type decisionFunc func(Verification) (bool, error)

// PlayCampaign pauses at the same decision point used by headless verification.
func PlayCampaign(ctx context.Context, incident string, seed int64, choose func(Verification) (bool, error)) (Verification, error) {
	var alternative bool
	gate := decisionFunc(func(snapshot Verification) (bool, error) {
		var err error
		alternative, err = choose(snapshot)
		return alternative, err
	})
	result, err := VerifyCampaign(context.WithValue(ctx, decisionKey{}, gate), incident, seed, "canonical")
	if alternative && incident != "lost-response" {
		result.Path = "losing"
	}
	return result, err
}

func (runtime *run) decide(ctx context.Context, fallback bool) (bool, error) {
	choose, ok := ctx.Value(decisionKey{}).(decisionFunc)
	if !ok {
		return fallback, nil
	}
	var live Verification
	var err error
	live.Deliveries, err = sqlitestore.ListSnapshots(ctx, runtime.sender)
	if err != nil {
		return false, err
	}
	live.Requests, live.Receipts, live.Shipments, err = sqlitestore.ReceiverCounts(ctx, runtime.receiver)
	if err != nil {
		return false, err
	}
	if err := runtime.addEvidence(ctx, &live); err != nil {
		return false, err
	}
	return choose(live)
}
