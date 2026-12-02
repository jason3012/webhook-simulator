package delivery

import "testing"

func TestStableID(t *testing.T) {
	first := StableID("event-1", "shipping")
	if first != StableID("event-1", "shipping") {
		t.Fatal("same event and destination must keep one delivery ID")
	}
	if first == StableID("event-2", "shipping") {
		t.Fatal("fresh event must create a fresh delivery ID")
	}
}
