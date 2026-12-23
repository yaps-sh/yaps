-- name: CreateAccount :exec
INSERT INTO account (id, username, created_at)
VALUES (@id, @username, @created_at);

-- name: GetAccount :one
SELECT *
FROM account
WHERE id = @id;

-- name: GetAccountByUsername :one
SELECT *
FROM account
WHERE username = @username;

-- name: CountAccounts :one
SELECT COUNT(*)
FROM account;

-- name: ScheduleAccountDeletion :exec
UPDATE account
SET deletion_due_at  = @deletion_due_at,
    deleted_by_admin = @by_admin
WHERE id = @id;

-- name: RestoreAccount :exec
UPDATE account
SET deletion_due_at = NULL
WHERE id = @id
  AND deletion_due_at > @now
  AND deleted_by_admin = 0;

-- name: KeepPastesOfDueAccounts :exec
-- Evidence and pastes with an open report outlive the account.
UPDATE paste
SET former_author = (SELECT username FROM account WHERE account.id = paste.account_id),
    removed_at    = coalesce(removed_at, @now),
    account_id    = NULL
WHERE account_id IN (SELECT account.id FROM account WHERE deletion_due_at <= @now)
  AND (evidence_until IS NOT NULL
    OR EXISTS (SELECT 1 FROM report WHERE report.paste_id = paste.id AND report.closed_at IS NULL));

-- name: DeletePastesOfDueAccounts :many
DELETE
FROM paste
WHERE account_id IN (SELECT id FROM account WHERE deletion_due_at <= @now)
RETURNING id;

-- name: DeleteDueAccounts :execrows
DELETE
FROM account
WHERE deletion_due_at <= @now;

-- name: CreatePasskey :exec
INSERT INTO passkey (id, account_id, name, credential, created_at)
VALUES (@id, @account_id, @name, @credential, @created_at);

-- name: ListPasskeys :many
SELECT *
FROM passkey
WHERE account_id = @account_id
ORDER BY created_at, id;

-- name: UsePasskey :exec
UPDATE passkey
SET credential   = @credential,
    last_used_at = @now
WHERE id = @id;

-- name: DeletePasskey :exec
-- Never deletes the last passkey, which would lock the person out.
DELETE
FROM passkey
WHERE passkey.id = @id
  AND passkey.account_id = @account_id
  AND (SELECT COUNT(*) FROM passkey AS other WHERE other.account_id = @account_id) > 1;

-- name: CreateRecoveryCode :exec
INSERT INTO recovery_code (account_id, code_hash)
VALUES (@account_id, @code_hash);

-- name: UseRecoveryCode :execrows
DELETE
FROM recovery_code
WHERE account_id = @account_id
  AND code_hash = @code_hash;

-- name: DeleteRecoveryCodes :exec
DELETE
FROM recovery_code
WHERE account_id = @account_id;

-- name: CountRecoveryCodes :one
SELECT COUNT(*)
FROM recovery_code
WHERE account_id = @account_id;

-- name: CreateSession :one
INSERT INTO session (token_hash, account_id, device, created_at, last_used_at, confirmed_at, recovering)
VALUES (@token_hash, @account_id, @device, @now, @now, @now, @recovering)
RETURNING *;

-- name: GetSession :one
SELECT sqlc.embed(session), sqlc.embed(account)
FROM session
         JOIN account ON account.id = session.account_id
WHERE session.token_hash = @token_hash
  AND session.last_used_at > @cutoff;

-- name: TouchSession :exec
UPDATE session
SET last_used_at = @now
WHERE id = @id;

-- name: ConfirmSession :exec
UPDATE session
SET confirmed_at = @now
WHERE id = @id;

-- name: FinishRecovery :exec
UPDATE session
SET recovering = 0
WHERE id = @id;

-- name: ListSessions :many
SELECT *
FROM session
WHERE account_id = @account_id
  AND last_used_at > @cutoff
ORDER BY last_used_at DESC, id DESC;

-- name: DeleteSession :exec
DELETE
FROM session
WHERE id = @id
  AND account_id = @account_id;

-- name: DeleteOtherSessions :exec
DELETE
FROM session
WHERE account_id = @account_id
  AND id != @keep;

-- name: DeleteExpiredSessions :exec
DELETE
FROM session
WHERE last_used_at <= @cutoff;

-- name: AcceptTerms :exec
UPDATE account
SET terms_version     = @version,
    terms_accepted_at = @now
WHERE id = @id;

-- name: CountActiveAdmins :one
SELECT COUNT(*)
FROM account
WHERE is_admin = 1
  AND restriction = ''
  AND deletion_due_at IS NULL;

-- name: SetAdmin :exec
UPDATE account
SET is_admin = @is_admin
WHERE id = @id;

-- name: SetRestriction :exec
UPDATE account
SET restriction = @restriction
WHERE id = @id;

-- name: RenameAccount :exec
UPDATE account
SET username = @username
WHERE id = @id;

-- name: AdminRestoreAccount :exec
UPDATE account
SET deletion_due_at  = NULL,
    deleted_by_admin = 0
WHERE id = @id;

-- name: ListAccounts :many
SELECT sqlc.embed(account),
       (SELECT count(*) FROM paste WHERE paste.account_id = account.id AND paste.removed_at IS NULL) AS pastes,
       (SELECT count(*) FROM report WHERE report.author_id = account.id)                             AS reports,
       CAST(coalesce((SELECT max(session.last_used_at) FROM session WHERE session.account_id = account.id),
                     (SELECT max(passkey.last_used_at) FROM passkey WHERE passkey.account_id = account.id),
                     account.created_at) AS text)                                                    AS last_active
FROM account
WHERE CAST(@search AS text) = ''
   OR instr(account.username, CAST(@search AS text)) > 0
ORDER BY account.created_at DESC, account.id
LIMIT @page_size OFFSET @skip;

-- name: CreateLink :exec
INSERT INTO link (token_hash, kind, account_id, created_by, created_at, expires_at)
VALUES (@token_hash, @kind, @account_id, @created_by, @now, @expires_at);

-- name: GetLink :one
SELECT *
FROM link
WHERE token_hash = @token_hash
  AND used_by IS NULL
  AND expires_at > @now;

-- name: UseLink :one
UPDATE link
SET used_by = @used_by
WHERE token_hash = @token_hash
  AND used_by IS NULL
  AND expires_at > @now
RETURNING *;

-- name: ListInvites :many
SELECT *
FROM link
WHERE kind = 'invite'
ORDER BY created_at DESC, id DESC;

-- name: DeleteInvite :execrows
DELETE
FROM link
WHERE id = @id
  AND kind = 'invite'
  AND used_by IS NULL;

-- name: DeleteAdminLinks :exec
DELETE
FROM link
WHERE kind = 'admin'
  AND used_by IS NULL;

-- name: DeleteRecoveryLinks :exec
DELETE
FROM link
WHERE kind = 'recovery'
  AND account_id = @account_id;

-- name: DeleteLinksBy :exec
DELETE
FROM link
WHERE used_by IS NULL
  AND created_by = (SELECT account.username FROM account WHERE account.id = @account_id);

-- name: RenameLinkCreator :exec
UPDATE link
SET created_by = @username
WHERE created_by = (SELECT account.username FROM account WHERE account.id = @account_id);

-- name: DeleteOldLinks :exec
DELETE
FROM link
WHERE expires_at <= @cutoff;

-- name: AddLogEntry :exec
INSERT INTO admin_log (created_at, actor, action, subject, detail)
VALUES (@now, @actor, @action, @subject, @detail);
