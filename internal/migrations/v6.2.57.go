package migrations

import (
	"log"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

// V6_2_57 is a FORK migration (full-mailbox retry, integrations listmonk/MAILBOX-FULL-RETRY-SPEC
// D6), not an upstream release. In one transaction (SET LOCAL lock_timeout = '5s') it
//   - creates campaign_resends: one row per (campaign, subscriber) a transactional campaign was
//     re-sent to once by POST /api/campaigns/:id/resend. The primary key is the "never twice"
//     rule. The send worker stamps sent_at (attempt succeeded) or error (attempt failed); the
//     endpoint stamps error for a failure between the claim and the queue. A row is never retried
//     and never deleted by code. No FK to subscribers (the campaign_sends shape);
//   - grants campaigns:resend to role 13 (Sunset API -- listmonk_sunset, the ListmonkBounce
//     Lambda's user) BY ID, only where the role exists, is a user role and lacks it. No other role
//     is granted (D6). Super Admin reaches the routes through auth.Perm's role-id bypass.
//
// ROLLBACK: re-release the previous image. The table and the role's extra permission are inert
// under it (an older image loads a role's permission strings unvalidated; only saving role 13 in
// the old UI would refuse the unknown permission). No DDL reversal is needed.
//
// The version key sits after the fork's v6.2.56; re-key in the same rebase if upstream ships a
// v6.2.57. Idempotent by construction.
func V6_2_57(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf, lo *log.Logger) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`SET LOCAL lock_timeout = '5s'`); err != nil {
		return err
	}
	if _, err := tx.Exec(campaignResendsDDL); err != nil {
		return err
	}
	res, err := tx.Exec(campaignResendGrantDDL)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil {
		lo.Printf("v6.2.57: campaign_resends ready; campaigns:resend granted to %d role(s)", n)
	}
	return tx.Commit()
}

// campaignResendsDDL is mirrored verbatim in schema.sql (after the v6.2.56 block). Keep the two
// identical (TestResendMigration_V6_2_57 asserts it).
const campaignResendsDDL = `
CREATE TABLE IF NOT EXISTS campaign_resends (
    campaign_id   INTEGER NOT NULL REFERENCES campaigns(id) ON DELETE CASCADE ON UPDATE CASCADE,
    subscriber_id INTEGER NOT NULL,
    claimed_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    sent_at       TIMESTAMP WITH TIME ZONE NULL,
    error         TEXT NULL,
    requested_by  TEXT NOT NULL,
    PRIMARY KEY (campaign_id, subscriber_id)
);
`

// campaignResendGrantDDL grants by role id (a name match fails silently on a re-cased name);
// type = 'user' -- list roles never hold a global permission. A fresh install has no role 13
// (cmd/install.go grants role 1 every permission of permissions.json), so it is a no-op there.
const campaignResendGrantDDL = `
UPDATE roles SET permissions = permissions || '{campaigns:resend}'
WHERE id = 13 AND type = 'user' AND NOT permissions @> '{campaigns:resend}';
`
