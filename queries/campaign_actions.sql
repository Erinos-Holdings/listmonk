-- name: lock-campaign-action-state
-- Fork (campaign action log, integrations listmonk/CAMPAIGN-ACTION-LOG-SPEC) -- campaign_actions is
-- INSERT-ONLY: no statement here or anywhere else updates or deletes a row (LISTMONK-HAZARDS;
-- cmd/campaign_actions_test.go greps every query file for it). The two deletes that record their
-- own rows are delete-campaign and delete-campaigns (queries/campaigns.sql).
-- D3 -- a user status writer's first statement, in its transaction: the row's status, name and
-- send_at, locked so from_status (and the send time, for a reschedule -- stage-4 S1) is what this
-- write replaces. Read again after the write (the lock is already held) for what it stored.
-- FOR NO KEY UPDATE (stage-4 S2): the status and group writes change no key column, so this is the
-- lock their UPDATE takes anyway and a foreign-key insert's FOR KEY SHARE on the campaign is not
-- blocked; a save that changes archive_slug (UNIQUE) upgrades the row lock in place.
SELECT status, name, send_at FROM campaigns WHERE id = $1 FOR NO KEY UPDATE;

-- name: insert-campaign-action
-- D3 -- a user-initiated row, in the same transaction as the change. $1 campaign id, $2 its name,
-- $3 action, $4 from_status, $5 to_status, $6 actor_kind, $7 user_id, $8 user_name.
INSERT INTO campaign_actions (campaign_id, campaign_name, action, from_status, to_status, actor_kind, user_id, user_name)
    VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
    RETURNING *;

-- name: insert-system-campaign-action
-- D5 -- the sender's best-effort row, after its own status write succeeded: the CURRENT name, no
-- from_status, nothing for a campaign that is gone. $1 campaign id, $2 action, $3 to_status,
-- $4 reason ('' = NULL).
INSERT INTO campaign_actions (campaign_id, campaign_name, action, from_status, to_status, actor_kind, reason)
    SELECT id, name, $2, NULL, $3, 'system', NULLIF($4::TEXT, '') FROM campaigns WHERE id = $1
    RETURNING *;

-- name: get-campaign-actions
-- D7 -- one campaign's rows (whether or not it still exists), newest first.
SELECT * FROM campaign_actions WHERE campaign_id = $1 ORDER BY created_at DESC, id DESC;

-- name: query-campaign-actions
-- D7 -- every row, including deleted campaigns', newest first; $1 > 0 filters to one campaign.
-- $2 offset, $3 limit (< 1 = all).
SELECT COUNT(*) OVER () AS total, * FROM campaign_actions
    WHERE ($1::INT = 0 OR campaign_id = $1::INT)
    ORDER BY created_at DESC, id DESC
    OFFSET $2 LIMIT (CASE WHEN $3::INT < 1 THEN NULL ELSE $3::INT END);
