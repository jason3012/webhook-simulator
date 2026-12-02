package tui

import (
	"strings"
	"testing"
)

func TestSanitizeControlsAndASCII(t *testing.T) {
	got := Sanitize("safe\x1b[31m café\x07", true, 80)
	if strings.ContainsRune(got, '\x1b') || strings.ContainsRune(got, '\x07') || strings.Contains(got, "é") {
		t.Fatalf("unsafe output %q", got)
	}
}
