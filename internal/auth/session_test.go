package auth

import (
	"testing"
	"time"
)

// Fork (session expiry) -- integrations DISABLED-USER-SESSIONS-SPEC I7: literal pins. Changing a
// session length is a deliberate hand edit here, and the Claude connector's grant
// (lambda/claude-connector/contract.ts TTL.grantS) is pinned to sessAbsoluteMax (I10).
func TestSessionLengths(t *testing.T) {
	if sessTTL != 3*24*time.Hour {
		t.Errorf("sessTTL (idle) = %v, want 72h (3 days)", sessTTL)
	}
	if sessAbsoluteMax != 7*24*time.Hour {
		t.Errorf("sessAbsoluteMax = %v, want 168h (7 days)", sessAbsoluteMax)
	}
	if sessTouchAfter != time.Hour {
		t.Errorf("sessTouchAfter = %v, want 1h (unchanged)", sessTouchAfter)
	}
}
