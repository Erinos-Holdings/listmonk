-- name: insert-doc-callout-event
-- Fork (documentation call-outs, integrations listmonk/DOC-CALLOUTS-SPEC D2/D5) -- append one Call-outs
-- tab event (accept / unaccept / modify / comment / publish). The table is append-only, so this file
-- holds only this INSERT and the SELECT below for it (TestNoMutatingCalloutQueries). Publish runs this
-- statement once per item inside one transaction (cmd/docs_callouts.go dbCalloutStore).
INSERT INTO doc_callout_events (callout_key, text_hash, action, note, user_id, user_name)
    VALUES ($1, $2, $3, $4, $5, $6) RETURNING id;

-- name: get-doc-callout-events
-- Every stored event, oldest first (the GET folds them per call-out, callouts.Resolve).
SELECT id, callout_key, text_hash, action, note, user_id, user_name, created_at
    FROM doc_callout_events ORDER BY id;
