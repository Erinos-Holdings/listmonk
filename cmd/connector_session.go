package main

// Fork (Claude connector session class) -- integrations
// lambda/claude-connector/CONNECTOR-SESSION-LENGTH-SPEC D2. The authenticator-code login step opens a
// connector-class session (90 days idle, 180 days at most, read-only) only when the Claude
// connector proves the sign-in is its own: the form field connector_proof is the lowercase hex
// HMAC-SHA256, keyed with ERINOS_CONNECTOR_SESSION_SECRET, of "connector-session-v1\n" followed by
// the challenge token. The class itself is named only in doTwofaVerify (TestConnectorClassSingleCallSite).

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"

	"github.com/knadh/listmonk/internal/auth"
	"github.com/labstack/echo/v4"
)

const (
	// connectorProofField is the code-step form field the Claude connector posts.
	connectorProofField = "connector_proof"
	// connectorProofPrefix is prepended to the challenge token before the MAC.
	connectorProofPrefix = "connector-session-v1\n"
)

// connectorProof is the expected proof for a challenge token under secret.
func connectorProof(secret, token string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(connectorProofPrefix + token))
	return hex.EncodeToString(m.Sum(nil))
}

// connectorProofOK reports whether this code-step request may open a connector-class session: the
// secret is set, the posted proof matches this request's challenge token (constant time), and the
// user is a `user` with the Claude connector switch on. A present proof that is refused logs one
// line with the reason and the username only -- never the proof, the token or the secret. An
// absent proof logs nothing.
func (a *App) connectorProofOK(c echo.Context, token string, u auth.User) bool {
	proof := c.FormValue(connectorProofField)
	if proof == "" {
		return false
	}

	reason := ""
	switch {
	case a.connectorSessionSecret == "":
		reason = "no secret"
	case subtle.ConstantTimeCompare([]byte(proof), []byte(connectorProof(a.connectorSessionSecret, token))) != 1:
		reason = "bad proof"
	case u.Type != auth.UserTypeUser || !u.ConnectorAccess:
		reason = "switch off"
	}
	if reason != "" {
		a.log.Printf("connector session refused (%s) for user %s; signing in with a browser session", reason, u.Username)
		return false
	}
	return true
}
