package delivery

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// RetryAfter returns whole-second logical ticks, rounded up and capped at an hour.
func RetryAfter(header string, now time.Time) int64 {
	const horizon = 3600
	header = strings.TrimSpace(header)
	if header == "" {
		return 0
	}
	if strings.Trim(header, "0123456789") == "" {
		seconds, err := strconv.ParseUint(header, 10, 64)
		if err != nil {
			return horizon
		}
		return int64(min(seconds, horizon))
	}
	when, err := http.ParseTime(header)
	if err != nil || !when.After(now) {
		return 0
	}
	delay := min(when.Sub(now), horizon*time.Second)
	return int64((delay + time.Second - 1) / time.Second)
}
