package delivery

import (
	"net/http"
	"testing"
	"time"
)

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		header string
		want   int64
	}{
		{"5", 5},
		{now.Add(5 * time.Second).Format(http.TimeFormat), 5},
		{now.Add(-time.Second).Format(http.TimeFormat), 0},
		{"999999999999999999999999999", 3600},
		{"-5", 0},
		{"invalid", 0},
	} {
		if got := RetryAfter(test.header, now); got != test.want {
			t.Errorf("RetryAfter(%q) = %d, want %d", test.header, got, test.want)
		}
	}
}
