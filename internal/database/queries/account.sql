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
SELECT count(*)
FROM account;

-- name: ScheduleAccountDeletion :exec
UPDATE account
SET deletion_due_at = @deletion_due_at
WHERE id = @id;

-- name: RestoreAccount :exec
UPDATE account
SET deletion_due_at = NULL
WHERE id = @id
  AND deletion_due_at > @now;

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

-- name: DeletePasskey :execrows
-- Never deletes the last passkey, which would lock the person out.
DELETE
FROM passkey
WHERE passkey.id = @id
  AND passkey.account_id = @account_id
  AND (SELECT count(*) FROM passkey AS other WHERE other.account_id = @account_id) > 1;

-- name: DeleteOtherPasskeys :exec
DELETE
FROM passkey
WHERE account_id = @account_id
  AND id != @keep;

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
SELECT count(*)
FROM recovery_code
WHERE account_id = @account_id;

-- name: CreateSession :one
INSERT INTO session (token_hash, account_id, device, created_at, last_used_at, confirmed_at, recovering_until)
VALUES (@token_hash, @account_id, @device, @now, @now, @now, @recovering_until)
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
SET recovering_until = NULL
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
INSERT INTO terms_acceptance (account_id, version, accepted_at)
VALUES (@account_id, @version, @accepted_at)
ON CONFLICT DO NOTHING;

-- name: HasAcceptedTerms :one
SELECT EXISTS (SELECT 1 FROM terms_acceptance WHERE account_id = @account_id AND version = @version);
