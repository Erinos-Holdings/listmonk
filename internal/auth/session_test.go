package auth

import (
	"testing"
	"time"
)

// Fork (session expiry) -- integrations DISABLED-USER-SESSIONS-SPEC I7 and
// lambda/claude-connector/CONNECTOR-SESSION-LENGTH-SPEC I1: literal pins. Changing a session length
// is a deliberate hand edit here, and the Claude connector's grant
// (lambda/claude-connector/contract.ts TTL.grantS) is pinned to connSessAbsoluteMax (I13).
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
	if connSessTTL != 90*24*time.Hour {
		t.Errorf("connSessTTL (connector idle) = %v, want 2160h (90 days)", connSessTTL)
	}
	if connSessAbsoluteMax != 180*24*time.Hour {
		t.Errorf("connSessAbsoluteMax = %v, want 4320h (180 days)", connSessAbsoluteMax)
	}
	if SessionConnector.idleOffset() != connSessTTL-sessTTL || SessionBrowser.idleOffset() != 0 {
		t.Errorf("idle offsets: connector %v (want %v), browser %v (want 0)", SessionConnector.idleOffset(), connSessTTL-sessTTL, SessionBrowser.idleOffset())
	}
	if SessionConnector.absoluteMax() != connSessAbsoluteMax || SessionBrowser.absoluteMax() != sessAbsoluteMax {
		t.Errorf("absolute caps: connector %v, browser %v", SessionConnector.absoluteMax(), SessionBrowser.absoluteMax())
	}
}
