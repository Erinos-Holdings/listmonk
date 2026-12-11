package core

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/knadh/listmonk/models"
	"github.com/labstack/echo/v4"
	"github.com/lib/pq"
)

// GetSubscriptions retrieves the subscriptions for a subscriber.
func (c *Core) GetSubscriptions(subID int, subUUID string, allLists bool) ([]models.Subscription, error) {
	var out []models.Subscription
	err := c.q.GetSubscriptions.Select(&out, subID, subUUID, allLists)
	if err != nil {
		c.log.Printf("error getting subscriptions: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorFetching", "name", "{globals.terms.subscribers}", "error", err.Error()))
	}

	return out, err
}

// AddSubscriptions adds list subscriptions to subscribers.
// backfill (fork, evergreen) marks the subscribers as not new -- see backfillStmt.
func (c *Core) AddSubscriptions(subIDs, listIDs []int, status string, backfill bool) error {
	_, err := c.AddSubscriptionsFlags(subIDs, listIDs, status, SessionFlags{Backfill: backfill})
	return err
}

// AddSubscriptionsFlags is AddSubscriptions with the full set of session flags (fork, sunset v2):
// ReleaseFinal lets the write release a FINAL hold -- see SessionFlags. It returns skipped_optout
// (fork, brand opt-out guard -- BRAND-OPTOUT-GUARD-SPEC D6): the people the guard refused at least
// one NEW row for.
func (c *Core) AddSubscriptionsFlags(subIDs, listIDs []int, status string, f SessionFlags) (int, error) {
	stmt, done, err := c.flagsStmt(c.q.AddSubscribersToLists, f)
	if err != nil {
		c.log.Printf("error preparing subscriptions write: %v", err)
		return 0, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.subscribers}", "error", err.Error()))
	}
	var skipped int
	if err := done(stmt.Get(&skipped, pq.Array(subIDs), pq.Array(listIDs), status)); err != nil {
		c.log.Printf("error adding subscriptions: %v", err)
		return 0, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.subscribers}", "error", err.Error()))
	}

	return skipped, nil
}

// AddSubscriptionsByQuery adds list subscriptions to subscribers by a given arbitrary query expression.
// sourceListIDs is the list of list IDs to filter the subscriber query with.
// backfill (fork, evergreen) marks the subscribers as not new -- see backfillStmt.
// Fork (brand opt-out guard, BRAND-OPTOUT-GUARD-SPEC D6) -- returns skipped_optout, as
// AddSubscriptionsFlags.
func (c *Core) AddSubscriptionsByQuery(searchStr, queryExp string, sourceListIDs, targetListIDs []int, status string, subStatus string, filter models.SubscriberFilter, backfill bool) (int, error) {
	if sourceListIDs == nil {
		sourceListIDs = []int{}
	}

	// Fork (list grid) -- the segment/lang filter, scoped to the SOURCE lists.
	queryExp, err := c.subscriberFilterExp(queryExp, sourceListIDs, filter)
	if err != nil {
		return 0, err
	}
	var skipped int
	if backfill {
		tx, txErr := c.db.Beginx()
		if txErr != nil {
			err = txErr
		} else if _, txErr := tx.Exec("SET LOCAL listmonk.backfill = 'true'"); txErr != nil {
			tx.Rollback()
			err = txErr
		} else if err = c.q.GetSubQueryTplWith(&skipped, searchStr, queryExp, c.q.AddSubscribersToListsByQuery, sourceListIDs, c.db, tx, subStatus, pq.Array(targetListIDs), status); err != nil {
			tx.Rollback()
		} else {
			err = tx.Commit()
		}
	} else {
		err = c.q.GetSubQueryTplWith(&skipped, searchStr, queryExp, c.q.AddSubscribersToListsByQuery, sourceListIDs, c.db, c.db, subStatus, pq.Array(targetListIDs), status)
	}
	if err != nil {
		c.log.Printf("error adding subscriptions by query: %v", err)
		return 0, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.subscribers}", "error", pqErrMsg(err)))
	}

	return skipped, nil
}

// DeleteSubscriptions delete list subscriptions from subscribers.
func (c *Core) DeleteSubscriptions(subIDs, listIDs []int) error {
	if _, err := c.q.DeleteSubscriptions.Exec(pq.Array(subIDs), pq.Array(listIDs)); err != nil {
		c.log.Printf("error deleting subscriptions: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.subscribers}", "error", err.Error()))

	}

	return nil
}

// DeleteSubscriptionsByQuery deletes list subscriptions from subscribers by a given arbitrary query expression.
// sourceListIDs is the list of list IDs to filter the subscriber query with.
func (c *Core) DeleteSubscriptionsByQuery(searchStr, queryExp string, sourceListIDs, targetListIDs []int, subStatus string, filter models.SubscriberFilter) error {
	if sourceListIDs == nil {
		sourceListIDs = []int{}
	}

	queryExp, err := c.subscriberFilterExp(queryExp, sourceListIDs, filter)
	if err != nil {
		return err
	}
	err = c.q.ExecSubQueryTpl(searchStr, queryExp, c.q.DeleteSubscriptionsByQuery, sourceListIDs, c.db, subStatus, pq.Array(targetListIDs))
	if err != nil {
		c.log.Printf("error deleting subscriptions by query: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.subscribers}", "error", pqErrMsg(err)))
	}

	return nil
}

// UnsubscribeLists sets list subscriptions to 'unsubscribed'.
func (c *Core) UnsubscribeLists(subIDs, listIDs []int, listUUIDs []string) error {
	if _, err := c.q.UnsubscribeSubscribersFromLists.Exec(pq.Array(subIDs), pq.Array(listIDs), pq.StringArray(listUUIDs)); err != nil {
		c.log.Printf("error unsubscribing from lists: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.subscribers}", "error", err.Error()))
	}

	return nil
}

// UnsubscribeBrand (fork, brand unsubscribe -- integrations BRAND-UNSUBSCRIBE-SPEC D4)
// unsubscribes subscribers from every MARKETING list of one brand: the brand tag, transactional
// excluded, as brand_marketing_list_ids defines it in SQL. The caller names the brand and never a
// list set, so there is exactly one definition of that set and it is not in Go. A held row is a
// real opt-out here (the person's own act) and its hold is released, final holds included; a
// plain already-unsubscribed row is left untouched. No row is ever inserted.
// Fork (campaign unsubscribes, integrations MATRIX-EXPORT-UNSUB-SPEC D2): it returns the DISTINCT ids
// of the subscribers whose rows the statement changed (RETURNING subscriber_id, one per row), so the
// caller records the Preferences route for those only.
func (c *Core) UnsubscribeBrand(subIDs []int, brand string) ([]int, error) {
	var rows []int
	if err := c.q.UnsubscribeBrand.Select(&rows, pq.Array(subIDs), brand); err != nil {
		c.log.Printf("error unsubscribing from brand: %v", err)
		return nil, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.subscribers}", "error", err.Error()))
	}

	seen := make(map[int]struct{}, len(rows))
	changed := make([]int, 0, len(rows))
	for _, id := range rows {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		changed = append(changed, id)
	}
	return changed, nil
}

// HoldSubscriptions (fork, holds) puts subscribers on hold on one list -- see the
// hold-subscribers-lists query for both modes. ifUpdatedBefore nil means no consent-time bound.
func (c *Core) HoldSubscriptions(subIDs []int, listID int, hold map[string]any, ifUpdatedBefore *time.Time, relabel bool) (models.HoldResult, error) {
	b, err := json.Marshal(hold)
	if err != nil {
		return models.HoldResult{}, echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}

	var rows []struct {
		models.HoldSkip
		Held bool `db:"held"`
	}
	if err := c.q.HoldSubscribersLists.Select(&rows, pq.Array(subIDs), listID, b, ifUpdatedBefore, relabel); err != nil {
		c.log.Printf("error holding subscriptions: %v", err)
		return models.HoldResult{}, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.subscribers}", "error", err.Error()))
	}

	out := models.HoldResult{Skipped: []models.HoldSkip{}}
	for _, r := range rows {
		if r.Held {
			out.Held++
		} else {
			out.Skipped = append(out.Skipped, r.HoldSkip)
		}
	}
	return out, nil
}

// UnsubscribeListsByQuery sets list subscriptions to 'unsubscribed' by a given arbitrary query expression.
// sourceListIDs is the list of list IDs to filter the subscriber query with.
func (c *Core) UnsubscribeListsByQuery(searchStr, queryExp string, sourceListIDs, targetListIDs []int, subStatus string, filter models.SubscriberFilter) error {
	if sourceListIDs == nil {
		sourceListIDs = []int{}
	}

	queryExp, err := c.subscriberFilterExp(queryExp, sourceListIDs, filter)
	if err != nil {
		return err
	}
	err = c.q.ExecSubQueryTpl(searchStr, queryExp, c.q.UnsubscribeSubscribersFromListsByQuery, sourceListIDs, c.db, subStatus, pq.Array(targetListIDs))
	if err != nil {
		c.log.Printf("error unsubscribing from lists by query: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorUpdating", "name", "{globals.terms.subscribers}", "error", pqErrMsg(err)))
	}

	return nil
}

// DeleteUnconfirmedSubscriptions sets list subscriptions to 'unsubscribed' by a given arbitrary query expression.
// sourceListIDs is the list of list IDs to filter the subscriber query with.
func (c *Core) DeleteUnconfirmedSubscriptions(beforeDate time.Time) (int, error) {
	res, err := c.q.DeleteUnconfirmedSubscriptions.Exec(beforeDate)
	if err != nil {
		c.log.Printf("error deleting unconfirmed subscribers: %v", err)
		return 0, echo.NewHTTPError(http.StatusInternalServerError,
			c.i18n.Ts("globals.messages.errorDeleting", "name", "{globals.terms.subscribers}", "error", pqErrMsg(err)))
	}

	n, _ := res.RowsAffected()
	return int(n), nil
}
