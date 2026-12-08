package main

// Fork (documentation call-outs) -- integrations listmonk/DOC-CALLOUTS-SPEC I7: Publish is all or
// nothing and writes one event per item, against the real table and queries (dbCalloutStore). A
// refused publish (an item not accepted) writes nothing; a publish of two accepted call-outs writes
// two publish events; a failure inside the transaction (the second insert refused by the action
// CHECK) leaves no row. Opt-in: LISTMONK_TEST_PG=<dsn>.

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/goyesql/v2"
	"github.com/knadh/listmonk/internal/callouts"
	_ "github.com/lib/pq"
)

const calloutTestDB = "listmonk_callouts_test"

func newCalloutDB(t *testing.T) (*sqlx.DB, dbCalloutStore) {
	t.Helper()
	dsn := os.Getenv("LISTMONK_TEST_PG")
	if dsn == "" {
		t.Skip("LISTMONK_TEST_PG not set")
	}
	admin, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	admin.MustExec("DROP DATABASE IF EXISTS " + calloutTestDB)
	admin.MustExec("CREATE DATABASE " + calloutTestDB)
	admin.Close()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + calloutTestDB
	db, err := sqlx.Connect("postgres", u.String())
	if err != nil {
		t.Fatalf("connect test db: %v", err)
	}
	t.Cleanup(func() {
		db.Close()
		if admin, err := sqlx.Connect("postgres", dsn); err == nil {
			admin.Exec("DROP DATABASE IF EXISTS " + calloutTestDB)
			admin.Close()
		}
	})
	schema, err := os.ReadFile(filepath.Join("..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	db.MustExec(string(schema))

	files, _ := filepath.Glob(filepath.Join("..", "queries", "*.sql"))
	qMap := goyesql.Queries{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		mp, err := goyesql.ParseBytes(b)
		if err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}
		for k, v := range mp {
			qMap[k] = v
		}
	}
	db = db.Unsafe()
	q := prepareQueries(qMap, db, ko)
	return db, dbCalloutStore{db: db, q: q}
}

func TestPublishAllOrNothing(t *testing.T) {
	db, store := newCalloutDB(t)
	a, _, _ := calloutsApp(t)
	a.calloutStore = store

	count := func(action string) int {
		var n int
		if err := db.Get(&n, `SELECT COUNT(*) FROM doc_callout_events WHERE action = $1`, action); err != nil {
			t.Fatal(err)
		}
		return n
	}
	k1, k2, k3 := "ajc-cta-primary", "sms-naming-convention", "ba-marked-late"
	h1, h2, h3 := calloutHash(t, a, k1), calloutHash(t, a, k2), calloutHash(t, a, k3)
	for _, kh := range [][2]string{{k1, h1}, {k2, h2}} {
		if code, body := callCallouts(t, a, approver, http.MethodPost, kh[0], postBody(kh[1], "accept", nil)); code != 200 {
			t.Fatalf("accept %s: %d %s", kh[0], code, body)
		}
	}
	if count("accept") != 2 {
		t.Fatal("accepts not stored")
	}

	items := func(kh ...[2]string) string {
		parts := make([]string, 0, len(kh))
		for _, p := range kh {
			parts = append(parts, `{"key":"`+p[0]+`","hash":"`+p[1]+`"}`)
		}
		return `{"items":[` + strings.Join(parts, ",") + `]}`
	}

	// One item not accepted: 409 naming it, nothing written.
	if code, msg := callCallouts(t, a, approver, http.MethodPost, "publish", items([2]string{k1, h1}, [2]string{k3, h3})); code != 409 || !strings.Contains(msg, k3) {
		t.Fatalf("partial publish: %d %s", code, msg)
	}
	if n := count("publish"); n != 0 {
		t.Fatalf("a refused publish wrote %d rows", n)
	}

	// A failure inside the transaction: the second insert breaks the action CHECK; no row lands.
	err := store.PublishCallouts([]callouts.Event{
		{Key: k1, TextHash: h1, Action: callouts.ActionPublish, UserID: 4, UserName: "Kaylinn"},
		{Key: k2, TextHash: h2, Action: "bogus", UserID: 4, UserName: "Kaylinn"},
	})
	if err == nil {
		t.Fatal("the bad insert was accepted")
	}
	if n := count("publish"); n != 0 {
		t.Fatalf("a failed transaction left %d publish rows", n)
	}

	// Both accepted: one publish event per item, and both read back as published.
	code, body := callCallouts(t, a, approver, http.MethodPost, "publish", items([2]string{k1, h1}, [2]string{k2, h2}))
	if code != 200 {
		t.Fatalf("publish: %d %s", code, body)
	}
	if n := count("publish"); n != 2 {
		t.Fatalf("publish rows %d, want 2", n)
	}
	for _, k := range []string{k1, k2} {
		if !strings.Contains(body, `"key":"`+k+`","hash"`) {
			t.Errorf("%s not in published: %s", k, body)
		}
	}
	// The served page now lacks the published element.
	if strings.Contains(adminDoc(t, a, "sms-admin"), `data-callout="sms-naming-convention"`) {
		t.Fatal("the published element is still served")
	}
}
