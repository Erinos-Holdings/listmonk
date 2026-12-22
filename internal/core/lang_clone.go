package core

import (
	"encoding/json"
	"net/http"
	"time"
)

// Fork (integrations listmonk/LANGUAGE-CLONE-BUTTON-SPEC B1/B2) -- the Language clone's signed modes
// to the review Lambda, which invokes the clone function synchronously and relays its answer.

// LangCloneTimeout is the clone routes' client timeout: the clone function answers each mode inside
// 20 s; under CloudFront's 30 s origin timeout in front of the admin UI.
const LangCloneTimeout = 28 * time.Second

const (
	// MaxLangCloneResponseBytes caps a clone answer read (rows, a status, a thumbnail): 1 MiB.
	MaxLangCloneResponseBytes = 1 << 20
	// MaxLangCloneImageResponseBytes caps the job image route's answer: a preview is at most 3 MB,
	// base64 inside JSON.
	MaxLangCloneImageResponseBytes = 6 << 20
)

var langCloneClient = &http.Client{Timeout: LangCloneTimeout}

// RequestLangClone signs req (a clone mode's body) and POSTs it through postSigned with the clone
// client and the given response limit. cfg.Client overrides the client (tests). Nothing is stored
// and nothing of the body is logged.
func RequestLangClone(cfg ReviewConfig, req any, limit int64) (json.RawMessage, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	return postSigned(cfg, body, langCloneClient, limit)
}
