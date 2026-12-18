-- name: create-user
-- Fork (Claude connector access, integrations listmonk/CONNECTOR-ACCESS-SPEC D2) -- $10 sets
-- connector_access; an API user is always false.
-- Fork (first sign-in password, integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D2) -- $11 sets
-- password_change_required, stored only for a user type with password login and a password.
INSERT INTO users (username, password_login, password, email, name, type, user_role_id, list_role_id, status, connector_access, password_change_required)
    VALUES($1, $2, (
        CASE
            -- For user types with password_login enabled, bcrypt and store the hash of the password.
            -- Fork (password policy, PASSWORD-POLICY-SPEC D8) -- bcrypt cost 12 (upstream 6).
            WHEN $6::user_type != 'api' AND $2 AND $3 != ''
                THEN CRYPT($3, GEN_SALT('bf', 12))
            WHEN $6 = 'api'
            -- For APIs, store the password (token) as-is.
                THEN $3
            ELSE NULL
        END
    ), $4, $5, $6, (SELECT id FROM roles WHERE id = $7 AND type = 'user'), (SELECT id FROM roles WHERE id = $8 AND type = 'list'), $9,
    $6::user_type != 'api' AND COALESCE($10::BOOLEAN, FALSE),
    $6::user_type != 'api' AND $2 AND COALESCE($3, '') != '' AND COALESCE($11::BOOLEAN, FALSE)) RETURNING id;

-- name: update-user
WITH u AS (
    -- Edit is only allowed if there are more than 1 active super users or
    -- if the only superadmin user's status/role isn't being changed.
    SELECT
        CASE
            WHEN (SELECT COUNT(*) FROM users WHERE id != $1 AND status = 'enabled' AND type = 'user' AND user_role_id = 1) = 0  AND ($8 != 1 OR $10 != 'enabled')
            THEN FALSE
            ELSE TRUE
        END AS canEdit
)
UPDATE users SET
    username=(CASE WHEN $2 != '' THEN $2 ELSE username END),
    password_login=$3,
    -- Fork (password policy, PASSWORD-POLICY-SPEC D8) -- bcrypt cost 12 (upstream 6).
    password=(
        CASE
            WHEN users.type = 'api' AND ($7 = '' OR $7 = 'api') THEN password
            WHEN $3 = TRUE THEN (CASE WHEN $4 != '' THEN CRYPT($4, GEN_SALT('bf', 12)) ELSE password END)
            ELSE NULL
        END
    ),
    email=(CASE WHEN $5 != '' THEN $5 ELSE email END),
    name=(CASE WHEN $6 != '' THEN $6 ELSE name END),
    type=(CASE WHEN $7 != '' THEN $7::user_type ELSE type END),
    user_role_id=(CASE WHEN $8 != 0 THEN (SELECT id FROM roles WHERE id = $8 AND type = 'user') ELSE user_role_id END),
    list_role_id=(
        CASE
            WHEN $9 < 0 THEN NULL
            WHEN $9 > 0 THEN (SELECT id FROM roles WHERE id = $9 AND type = 'list')
            ELSE list_role_id END
    ),
    status=(CASE WHEN $10 != '' THEN $10::user_status ELSE status END),
    -- Fork (Claude connector access, integrations listmonk/CONNECTOR-ACCESS-SPEC D2) -- $11 NULL (the
    -- key absent or null) keeps the stored value; a row whose RESULTING type is api is always false.
    connector_access=(
        CASE
            WHEN (CASE WHEN $7 != '' THEN $7::user_type ELSE type END) = 'api' THEN FALSE
            ELSE COALESCE($11::BOOLEAN, connector_access)
        END
    ),
    -- Fork (first sign-in password, integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D2) -- a sent
    -- password stores $12 (TRUE for another user's row, FALSE for the manager's own); no password
    -- keeps the stored value; password login off or a resulting api type is always FALSE.
    password_change_required=(
        CASE
            WHEN (CASE WHEN $7 != '' THEN $7::user_type ELSE type END) = 'api' OR $3 = FALSE THEN FALSE
            WHEN $4 != '' THEN COALESCE($12::BOOLEAN, FALSE)
            ELSE password_change_required
        END
    ),
    updated_at=NOW()
    WHERE id=$1 AND (SELECT canEdit FROM u) = TRUE;

-- name: delete-users
WITH u AS (
    SELECT COUNT(*) AS num FROM users WHERE NOT(id = ANY($1)) AND user_role_id=1 AND type='user' AND status='enabled'
)
DELETE FROM users WHERE id = ALL($1) AND (SELECT num FROM u) > 0;

-- name: get-users
WITH ur AS (
    SELECT id, name, permissions FROM roles WHERE type = 'user' AND parent_id IS NULL
),
-- Fork (brand roles, integrations listmonk/BRAND-ROLES-SPEC D2) -- a list role's lists are its brand
-- grants resolved live by role_list_grants (the ONE resolution, shared with get-user and
-- get-list-roles); the per-list child rows (roles.parent_id) are never read.
lr AS (
    SELECT r.id, r.name FROM roles r WHERE r.type = 'list' AND r.parent_id IS NULL
)
SELECT
    users.*,
    -- Fork (two-factor, integrations PASSKEY-2FA-SPEC D1).
    (SELECT COUNT(*) FROM user_passkeys p WHERE p.user_id = users.id) AS passkey_count,
    ur.id AS user_role_id,
    ur.name AS user_role_name,
    ur.permissions AS user_role_permissions,
    lr.id AS list_role_id,
    lr.name AS list_role_name,
    CASE WHEN lr.id IS NOT NULL THEN (
        SELECT COALESCE(JSONB_AGG(JSONB_BUILD_OBJECT('id', g.list_id, 'name', g.list_name, 'brand', g.brand,
            'permissions', g.permissions) ORDER BY g.list_id), '[]'::JSONB)
        FROM role_list_grants(lr.id) g
    ) END AS list_role_perms,
    CASE WHEN lr.id IS NOT NULL THEN (
        SELECT COALESCE(JSONB_AGG(JSONB_BUILD_OBJECT('brand', b.brand, 'level', b.level)
            ORDER BY b.level DESC, b.brand NULLS FIRST), '[]'::JSONB)
        FROM role_brands b WHERE b.role_id = lr.id
    ) END AS list_role_brands
FROM users
    LEFT JOIN ur ON users.user_role_id = ur.id
    LEFT JOIN lr ON users.list_role_id = lr.id
    ORDER BY users.created_at;

-- name: get-user
WITH sel AS (
    SELECT * FROM users
    WHERE
    (
        CASE
            WHEN $1::INT != 0 THEN users.id = $1
            WHEN $2::TEXT != '' THEN username = $2
            WHEN $3::TEXT != '' THEN email = $3
        END
    )
)
SELECT
    sel.*,
    -- Fork (two-factor, integrations PASSKEY-2FA-SPEC D1).
    (SELECT COUNT(*) FROM user_passkeys p WHERE p.user_id = sel.id) AS passkey_count,
    ur.id AS user_role_id,
    ur.name AS user_role_name,
    ur.permissions AS user_role_permissions,
    lr.id AS list_role_id,
    lr.name AS list_role_name,
    -- Fork (brand roles, integrations listmonk/BRAND-ROLES-SPEC D2) -- get-users' projection over
    -- role_list_grants, verbatim; the per-list child rows are never read.
    CASE WHEN lr.id IS NOT NULL THEN (
        SELECT COALESCE(JSONB_AGG(JSONB_BUILD_OBJECT('id', g.list_id, 'name', g.list_name, 'brand', g.brand,
            'permissions', g.permissions) ORDER BY g.list_id), '[]'::JSONB)
        FROM role_list_grants(lr.id) g
    ) END AS list_role_perms,
    CASE WHEN lr.id IS NOT NULL THEN (
        SELECT COALESCE(JSONB_AGG(JSONB_BUILD_OBJECT('brand', b.brand, 'level', b.level)
            ORDER BY b.level DESC, b.brand NULLS FIRST), '[]'::JSONB)
        FROM role_brands b WHERE b.role_id = lr.id
    ) END AS list_role_brands
FROM sel
    LEFT JOIN roles ur ON sel.user_role_id = ur.id AND ur.type = 'user' AND ur.parent_id IS NULL
    LEFT JOIN roles lr ON sel.list_role_id = lr.id AND lr.type = 'list' AND lr.parent_id IS NULL;


-- name: get-api-tokens
SELECT username, password FROM users WHERE status='enabled' AND type='api';

-- name: login-user
WITH u AS (
    SELECT users.*, r.name as role_name, r.permissions FROM users
    LEFT JOIN roles r ON (r.id = users.user_role_id)
    WHERE username = $1 AND status != 'disabled' AND password_login = TRUE
    AND CRYPT($2, password) = password
)
-- Fork (integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D6) -- the row must still hold the password
-- verified above: a password set while CRYPT ran (or held the row) refuses the login.
UPDATE users SET loggedin_at = NOW() WHERE id = (SELECT id FROM u) AND password = (SELECT password FROM u) RETURNING *;

-- name: update-user-profile
-- Fork (password policy, PASSWORD-POLICY-SPEC D8) -- bcrypt cost 12 (upstream 6).
UPDATE users SET name=$2, email=(CASE WHEN password_login THEN $3 ELSE email END),
    password=(CASE WHEN $4 = TRUE THEN (CASE WHEN $5 != '' THEN CRYPT($5, GEN_SALT('bf', 12)) ELSE password END) ELSE NULL END),
    -- Fork (first sign-in password, integrations listmonk/FIRST-LOGIN-PASSWORD-SPEC D2) -- the
    -- person's own password: a sent one clears the flag. No input can set it.
    password_change_required=(CASE WHEN $5 != '' THEN FALSE ELSE password_change_required END)
    -- Fork (FIRST-LOGIN-PASSWORD-SPEC D6) -- $6, when not empty, is the password hash the caller
    -- checked: a password set by anyone since then is never overwritten.
    WHERE id=$1 AND ($6 = '' OR password = $6);

-- name: update-user-login
UPDATE users SET loggedin_at=NOW(), avatar=(CASE WHEN $2 != '' THEN $2 ELSE avatar END) WHERE id=$1;

-- name: set-user-twofa
-- Fork (two-factor, integrations PASSKEY-2FA-SPEC D8) -- a cleared key is NULL, not ''.
UPDATE users SET twofa_type=$2::twofa_type, twofa_key=NULLIF($3, ''), updated_at=NOW() WHERE id=$1;

-- name: delete-user-sessions
DELETE FROM sessions WHERE data->>'user_id' = $1 AND ($2 = '' OR id != $2);

-- name: delete-user-connector-sessions
-- Fork (integrations CONNECTOR-SESSION-LENGTH-SPEC D5) -- a user's connector-class sessions only
-- (the Claude connector switch went off); their browser sessions are kept.
DELETE FROM sessions WHERE data->>'user_id' = $1 AND data->>'kind' = 'connector';

-- Fork (two-factor, integrations PASSKEY-2FA-SPEC D5 to D8). Every factor writer runs in one
-- transaction that first takes lock-user-factors, then reads get-user-factors (a new snapshot under
-- READ COMMITTED, so it sees any writer that held the lock before), then writes. A check and its
-- write therefore cannot interleave with another factor change for the same user.

-- name: lock-user-factors
SELECT id FROM users WHERE id = $1 FOR UPDATE;

-- name: get-user-factors
SELECT twofa_type, (SELECT COUNT(*) FROM user_passkeys WHERE user_id = $1) AS passkey_count, COALESCE(password, '') AS password FROM users WHERE id = $1;

-- name: get-user-passkeys
SELECT * FROM user_passkeys WHERE user_id = $1 ORDER BY id;

-- name: insert-user-passkey
INSERT INTO user_passkeys (user_id, credential_id, credential, name) VALUES ($1, $2, $3::JSONB, $4) RETURNING id;

-- name: update-user-passkey-login
UPDATE user_passkeys SET credential = $3::JSONB, last_used_at = NOW() WHERE id = $1 AND user_id = $2;

-- name: delete-user-passkey
DELETE FROM user_passkeys WHERE id = $1 AND user_id = $2;

-- name: delete-user-passkeys
DELETE FROM user_passkeys WHERE user_id = $1;

-- name: verify-user-password
-- Step-up by password. Read-only, unlike login-user, so it never rewrites loggedin_at.
SELECT id FROM users WHERE id = $1 AND password_login = TRUE AND CRYPT($2, password) = password;
