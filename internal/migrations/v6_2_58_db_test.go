package migrations

// Fork (SMS Admin read) -- integrations listmonk/SMS-READ-SPEC I5: v6.2.58 grants role 1 sms:get
// once over two runs and grants no other role. The role-1 superset invariant is
// TestSuperAdminHoldsEveryPermission. Same opt-in harness as evergreen_db_test.go
// (LISTMONK_TEST_PG).

import (
	"log"
	"os"
	"testing"
)

func TestSMSGetGrant_V6_2_58(t *testing.T) {
	h := newEvergreenHarness(t)
	lo := log.New(os.Stderr, "", 0)

	var admin, marketing int
	h.db.Get(&admin, `INSERT INTO roles (type, name, permissions) VALUES ('user', 'Super Admin', '{campaigns:get,sms:manage}') RETURNING id`)
	if admin != 1 {
		t.Skipf("harness created the admin role as id %d, not 1 (fresh database expected)", admin)
	}
	h.db.Get(&marketing, `INSERT INTO roles (type, name, permissions) VALUES ('user', 'Marketing', '{campaigns:get,sms:manage}') RETURNING id`)

	for i := 1; i <= 2; i++ {
		if err := V6_2_58(h.db, nil, nil, lo); err != nil {
			t.Fatalf("V6_2_58 run %d: %v", i, err)
		}
	}
	if p := permSet(t, h, admin); !p["sms:get"] || !p["sms:manage"] || !p["campaigns:get"] {
		t.Fatalf("role 1 after v6.2.58: %v", p)
	}
	var grants int
	h.db.Get(&grants, `SELECT COUNT(*) FROM roles, UNNEST(permissions) p WHERE id = 1 AND p = 'sms:get'`)
	if grants != 1 {
		t.Fatalf("role 1 carries sms:get %d times after two runs, want 1", grants)
	}
	var others int
	h.db.Get(&others, `SELECT COUNT(*) FROM roles WHERE id <> 1 AND permissions @> '{sms:get}'`)
	if others != 0 {
		t.Fatalf("%d non-admin role(s) were granted sms:get", others)
	}
}
