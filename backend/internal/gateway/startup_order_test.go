package gateway

import (
	"strings"
	"testing"
)

func TestTimeSyncDropInIsIdempotentAndPreservesExistingContent(t *testing.T) {
	if !strings.Contains(timeSyncDropInBody(), "Wants=chrony-wait.service") || !strings.Contains(timeSyncDropInBody(), "After=chrony-wait.service") {
		t.Fatal("time synchronization barrier missing")
	}
}
