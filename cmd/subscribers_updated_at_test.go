package main

// Fork (integrations lambda/clerk-sms/RECONCILE-INCREMENTAL-SPEC I1) -- ClerkReconcile's incremental
// convergence reads the subscribers whose `updated_at` moved (GET /api/subscribers?order_by=updated_at)
// as its change signal for `attribs.shop_links`. So every statement in queries/*.sql that assigns
// `attribs` on `subscribers` must also assign `updated_at` in the same statement: an UPDATE's SET
// list, and an INSERT's ON CONFLICT DO UPDATE SET list. A plain INSERT relies on the column default
// (schema.sql: `updated_at ... DEFAULT NOW()`), which this test also pins. Static: no database.
// Not covered (spec F2): raw SQL run by hand or over SSM, and migrations.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	attribsSQLComment   = regexp.MustCompile(`(?m)--.*$`)
	attribsUpdateSubs   = regexp.MustCompile(`(?is)\bUPDATE\s+subscribers(?:\s+(?:AS\s+)?([a-z_][a-z0-9_]*))?\s+SET\b`)
	attribsInsertSubs   = regexp.MustCompile(`(?is)\bINSERT\s+INTO\s+subscribers\b(?:\s+(?:AS\s+)?[a-z_][a-z0-9_]*)?\s*\(`)
	attribsDoUpdateSet  = regexp.MustCompile(`(?is)\bDO\s+UPDATE\s+SET\b`)
	attribsSetListEnd   = regexp.MustCompile(`(?is)^\b(WHERE|FROM|RETURNING)\b`)
	attribsUpdatedAtDef = regexp.MustCompile(`(?is)CREATE TABLE subscribers \(.*?\bupdated_at\s+TIMESTAMP WITH TIME ZONE[^,\n]*DEFAULT NOW\(\)`)
)

// setListAt returns the SET list starting at `start`: text up to the first WHERE / FROM / RETURNING
// at parenthesis depth 0, a closing parenthesis below depth 0 (the end of a CTE), a `;`, or the end.
func setListAt(sql string, start int) string {
	return scanSQL(sql, start, true)
}

// statementAt returns the statement starting at `start`, up to a closing parenthesis below depth 0
// (the end of a CTE), a `;`, or the end.
func statementAt(sql string, start int) string {
	return scanSQL(sql, start, false)
}

func scanSQL(sql string, start int, stopAtClause bool) string {
	depth := 0
	for i := start; i < len(sql); i++ {
		switch sql[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return sql[start:i]
			}
		case ';':
			if depth == 0 {
				return sql[start:i]
			}
		case '\'':
			// Skip a string literal ('' escapes included).
			for i++; i < len(sql); i++ {
				if sql[i] == '\'' {
					if i+1 < len(sql) && sql[i+1] == '\'' {
						i++
						continue
					}
					break
				}
			}
		default:
			if stopAtClause && depth == 0 && (i == start || !isIdentByte(sql[i-1])) && attribsSetListEnd.MatchString(sql[i:]) {
				return sql[start:i]
			}
		}
	}
	return sql[start:]
}

func isIdentByte(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// assignedColumns splits a SET list at depth-0 commas and returns each item's target column.
func assignedColumns(set string) map[string]bool {
	out := map[string]bool{}
	depth, from := 0, 0
	items := []string{}
	for i := 0; i < len(set); i++ {
		switch set[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				items = append(items, set[from:i])
				from = i + 1
			}
		}
	}
	items = append(items, set[from:])
	for _, it := range items {
		eq := strings.Index(it, "=")
		if eq < 0 {
			continue
		}
		col := strings.ToLower(strings.TrimSpace(it[:eq]))
		if dot := strings.LastIndex(col, "."); dot >= 0 {
			col = col[dot+1:]
		}
		out[col] = true
	}
	return out
}

func TestAttribsWritersSetUpdatedAt(t *testing.T) {
	schema, err := os.ReadFile(filepath.Join("..", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if !attribsUpdatedAtDef.Match(schema) {
		t.Fatal("schema.sql: subscribers.updated_at no longer defaults to NOW() -- a plain INSERT would not stamp it")
	}

	files, err := filepath.Glob(filepath.Join("..", "queries", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("queries: %v (%d files)", err, len(files))
	}
	attribsWriters := map[string]bool{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range strings.Split(string(b), "-- name:")[1:] {
			name := strings.TrimSpace(strings.SplitN(q, "\n", 2)[0])
			writer, missing := attribsWriterCheck(q)
			if writer {
				attribsWriters[name] = true
			}
			if missing {
				t.Errorf("%s %s: assigns subscribers.attribs without updated_at in the same SET list -- the Clerk convergence's change signal would miss it", filepath.Base(f), name)
			}
		}
	}

	// The parser must still see the known attribs writers -- an empty result would pass vacuously.
	for _, want := range []string{"upsert-subscriber", "upsert-subscriber-fill", "update-subscriber", "update-subscriber-with-lists", "join-brand"} {
		if !attribsWriters[want] {
			t.Errorf("%s: not recognised as an attribs writer -- the parser no longer sees it", want)
		}
	}

	// The check itself catches the defect it exists for (each shape, with and without updated_at).
	t.Run("parser", func(t *testing.T) {
		cases := []struct {
			sql             string
			writer, missing bool
		}{
			{"UPDATE subscribers SET name=$2, attribs=$3 WHERE id=$1;", true, true},
			{"UPDATE subscribers SET attribs=$3, updated_at=NOW() WHERE id=$1;", true, false},
			{"WITH s AS (UPDATE subscribers sb SET attribs = (sb.attribs || $2) FROM x WHERE sb.id = x.id RETURNING sb.id) SELECT 1;", true, true},
			{"WITH s AS (INSERT INTO subscribers as s (uuid, attribs) VALUES($1, $2) ON CONFLICT (email) DO UPDATE SET attribs=$2 RETURNING id) SELECT 1;", true, true},
			{"WITH s AS (INSERT INTO subscribers as s (uuid, attribs) VALUES($1, $2) ON CONFLICT (email) DO UPDATE SET attribs=$2, updated_at=NOW() RETURNING id) SELECT 1;", true, false},
			{"UPDATE subscribers SET status='blocklisted' WHERE id=$1;", false, false},
			{"UPDATE subscriber_lists SET meta=$2 WHERE subscriber_id=$1;", false, false},
		}
		for _, c := range cases {
			if w, m := attribsWriterCheck(c.sql); w != c.writer || m != c.missing {
				t.Errorf("%q: writer=%v missing=%v, want %v/%v", c.sql, w, m, c.writer, c.missing)
			}
		}
	})
}

// attribsWriterCheck reports whether one named query assigns subscribers.attribs, and whether any
// such assignment's SET list lacks updated_at.
func attribsWriterCheck(q string) (writer, missing bool) {
	sql := attribsSQLComment.ReplaceAllString(q, "")
	var sets []string
	for _, m := range attribsUpdateSubs.FindAllStringIndex(sql, -1) {
		sets = append(sets, setListAt(sql, m[1]))
	}
	for _, m := range attribsInsertSubs.FindAllStringIndex(sql, -1) {
		// The INSERT's own extent: from its column list to the end of the statement or CTE.
		stmt := statementAt(sql, m[1]-1)
		if loc := attribsDoUpdateSet.FindStringIndex(stmt); loc != nil {
			sets = append(sets, setListAt(stmt, loc[1]))
		}
	}
	for _, set := range sets {
		cols := assignedColumns(set)
		if !cols["attribs"] {
			continue
		}
		writer = true
		if !cols["updated_at"] {
			missing = true
		}
	}
	return writer, missing
}
