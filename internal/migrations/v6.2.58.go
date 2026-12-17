package migrations

import (
	"log"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/koanf/v2"
	"github.com/knadh/stuffbin"
)

// V6_2_58 is a FORK migration (SMS Admin read, integrations listmonk/SMS-READ-SPEC D4), not an
// upstream release. No DDL. It grants sms:get to Super Admin (role 1) -- the v6.2.44 grant pattern:
// an upgraded database gets a new permission on role 1 only by migration
// (TestSuperAdminHoldsEveryPermission). No other role is granted: sms:manage already opens both
// reads.
//
// ROLLBACK: pin the previous image (erinos.677). The grant is inert to it -- but a role carrying
// sms:get cannot be re-saved on the older binary (it refuses an unknown permission, the v6.2.14
// note); strip it from that one role only if a role edit is needed before re-release, and tick
// sms:get on it again after the re-release (this migration does not run twice):
//
//	UPDATE roles SET permissions = array_remove(permissions, 'sms:get') WHERE id = <role>;
//
// The version key sits after the fork's v6.2.57; re-key in the same rebase if upstream ships a
// v6.2.58. Idempotent by construction.
func V6_2_58(db *sqlx.DB, fs stuffbin.FileSystem, ko *koanf.Koanf, lo *log.Logger) error {
	_, err := db.Exec(smsGetGrantDDL)
	return err
}

// smsGetGrantDDL is the v6.2.14 grant pattern. A fresh install needs nothing: schema.sql carries no
// role rows, and cmd/install.go grants role 1 every permission of permissions.json.
const smsGetGrantDDL = `
UPDATE roles SET permissions = permissions || '{sms:get}' WHERE id = 1 AND NOT permissions @> '{sms:get}';
`
