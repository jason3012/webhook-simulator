package scenario

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jason3012/webhook-simulator/internal/delivery"
	"github.com/jason3012/webhook-simulator/internal/sqlitestore"
)

func BenchmarkLoopbackDelivery(b *testing.B) {
	for _, workers := range []int{1, 2, 4} {
		for _, workload := range []struct {
			name string
			size int
		}{{"healthy", 100}, {"outage", 1000}, {"destination-isolation", 100}} {
			b.Run(fmt.Sprintf("%s/workers-%d", workload.name, workers), func(b *testing.B) {
				var totals [6]float64
				for b.Loop() {
					report, err := measureLoopback(workload.name, workload.size, workers)
					if err != nil {
						b.Fatal(err)
					}
					for index, value := range report {
						totals[index] += value
					}
				}
				for index, metric := range []string{"ack_p50_ms", "ack_p95_ms", "drain_deliveries/s", "recovery_ms", "healthy_queue_p95_ms", "requests/delivery"} {
					b.ReportMetric(totals[index]/float64(b.N), metric)
				}
			})
		}
	}
}

func measureLoopback(workload string, size, workers int) ([6]float64, error) {
	var report [6]float64
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var restored atomic.Bool
	runtime, err := startRouteIncident(func(r *http.Request) int {
		if workload == "outage" && !restored.Load() {
			return http.StatusServiceUnavailable
		}
		if workload == "destination-isolation" && r.URL.Path == "/shipping" {
			select {
			case <-time.After(5 * time.Millisecond):
			case <-r.Context().Done():
				return http.StatusRequestTimeout
			}
		}
		return http.StatusNoContent
	})
	if err != nil {
		return report, err
	}
	defer runtime.close()
	accepted := make(map[string]time.Time, size)
	for index := range size {
		destination := "shipping"
		if workload == "destination-isolation" && index%2 == 0 {
			destination = "inventory"
		}
		id, err := sqlitestore.Publish(ctx, runtime.sender, fmt.Sprintf("event-%d", index), `{}`, destination, runtime.route("/"+destination), 0, 3)
		if err != nil {
			return report, err
		}
		accepted[id] = time.Now()
	}
	if workload != "destination-isolation" {
		if err := sqlitestore.ConfigureDestination(ctx, runtime.sender, "shipping", workers, false, 0); err != nil {
			return report, err
		}
	}
	var ack, healthyAge []time.Duration
	var mu sync.Mutex
	drain := func(tick int64) error {
		var group sync.WaitGroup
		failures := make(chan error, workers)
		for index := range workers {
			group.Go(func() {
				owner := fmt.Sprintf("benchmark-%d", index+1)
				for {
					claim, err := sqlitestore.ClaimNext(ctx, runtime.sender, owner, tick, 5)
					if errors.Is(err, delivery.ErrNoEligibleDelivery) {
						return
					}
					if err != nil {
						failures <- err
						return
					}
					age := time.Since(accepted[claim.DeliveryID])
					snapshot, err := runtime.sendClaim(ctx, claim, tick)
					if err != nil {
						failures <- err
						return
					}
					if snapshot.Status == delivery.Delivered {
						mu.Lock()
						ack = append(ack, time.Since(accepted[claim.DeliveryID]))
						if workload != "destination-isolation" || claim.Destination == "inventory" {
							healthyAge = append(healthyAge, age)
						}
						mu.Unlock()
					}
				}
			})
		}
		group.Wait()
		close(failures)
		var err error
		for failure := range failures {
			err = errors.Join(err, failure)
		}
		return err
	}
	var tick int64
	if workload == "outage" {
		if err := drain(0); err != nil {
			return report, err
		}
		tick = 1
	}
	started := time.Now()
	restored.Store(true)
	if err := drain(tick); err != nil {
		return report, err
	}
	elapsed := time.Since(started)
	requests, receipts, shipments, err := sqlitestore.ReceiverCounts(ctx, runtime.receiver)
	if err != nil {
		return report, err
	}
	expected := size
	if workload == "outage" {
		expected *= 2
		report[3] = float64(elapsed) / float64(time.Millisecond)
	}
	if len(ack) != size || receipts != size || shipments != size || requests != expected {
		return report, fmt.Errorf("expected %d acknowledgements, receipts and shipments with %d requests; got %d, %d, %d and %d", size, expected, len(ack), receipts, shipments, requests)
	}
	report[0] = percentileMS(ack, 50)
	report[1] = percentileMS(ack, 95)
	report[2] = float64(size) / elapsed.Seconds()
	report[4] = percentileMS(healthyAge, 95)
	report[5] = float64(requests) / float64(size)
	return report, nil
}

func percentileMS(values []time.Duration, percentile int) float64 {
	slices.Sort(values)
	index := (len(values)*percentile+99)/100 - 1
	return float64(values[index]) / float64(time.Millisecond)
}
