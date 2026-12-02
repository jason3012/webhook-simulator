package delivery

import "fmt"

type Status string

const (
	Queued      Status = "queued"
	Inflight    Status = "inflight"
	RetryWait   Status = "retry_wait"
	Delivered   Status = "delivered"
	Terminal    Status = "terminal"
	Quarantined Status = "quarantined"
)

type Claim struct {
	DeliveryID    string
	EventID       string
	Destination   string
	Route         string
	Payload       string
	Generation    int
	Attempt       int
	EpochAttempt  int
	Owner         string
	LeaseDeadline int64
}

type Snapshot struct {
	DeliveryID string `json:"delivery_id"`
	EventID    string `json:"event_id"`
	Status     Status `json:"status"`
	Attempts   int    `json:"attempts"`
	RetryEpoch int    `json:"retry_epoch"`
	LastError  string `json:"last_error,omitempty"`
}

var ErrNoEligibleDelivery = fmt.Errorf("no eligible delivery")
