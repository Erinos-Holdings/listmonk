package core

import (
	"net/http"

	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
)

// Fork (integrations lambda/clerk-sms/RECONCILE-LOOKUP-SPEC D1). The batched exact-email read behind
// POST /api/subscribers/lookup: the ClerkReconcile convergence reads every contact's subscriber in
// one indexed statement instead of one anchored `search` regex (two full-table scans) per email.

// SubscriberLookup is one matched subscriber: id, the email as stored, and attribs. Nothing else.
type SubscriberLookup struct {
	ID      int         `db:"id" json:"id"`
	Email   string      `db:"email" json:"email"`
	Attribs models.JSON `db:"attribs" json:"attribs"`
}

// LookupSubscribersByEmail returns every subscriber whose LOWER(email) is one of emails (already
// trimmed + lowercased by the handler). Unmatched addresses are simply absent; every status is
// returned. An empty input makes no query.
func (c *Core) LookupSubscribersByEmail(emails []string) ([]SubscriberLookup, error) {
	out := []SubscriberLookup{}
	if len(emails) == 0 {
		return out, nil
	}
	if err := c.q.LookupSubscribersByEmail.Select(&out, pq.Array(emails)); err != nil {
		c.log.Printf("error looking up subscribers by email: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.subscribers}", "error", pqErrMsg(err)))
	}
	return out, nil
}
