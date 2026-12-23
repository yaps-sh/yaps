-- name: CreatePaste :exec
INSERT INTO paste (id, filename, detected_language, content, size_bytes, expires_at, created_at, burn_after_read,
                   account_id, visibility, visitor)
VALUES (@id, @filename, @detected_language, @content, @size_bytes, @expires_at, @created_at, @burn_after_read,
        @account_id, @visibility, @visitor);

-- name: GetPaste :one
-- The one rule for who can open a paste. Every way to read one goes through it,
-- and a paste someone can't open looks exactly like one that doesn't exist.
SELECT sqlc.embed(paste), account.username
FROM paste
         LEFT JOIN account ON account.id = paste.account_id
WHERE paste.id = @id
  AND paste.expires_at > @now
  AND paste.removed_at IS NULL
  AND paste.hidden_reason IS NULL
  AND account.deletion_due_at IS NULL
  AND coalesce(account.restriction, '') != 'suspended'
  AND (paste.visibility != 'private'
    OR paste.account_id = @viewer
    OR EXISTS (SELECT 1 FROM paste_share WHERE paste_share.paste_id = paste.id AND paste_share.account_id = @viewer));

-- name: GetHiddenReason :one
-- The author learns why a paste is hidden, except after a child safety report.
SELECT CAST(paste.hidden_reason AS text) AS reason, paste.hidden_note
FROM paste
WHERE id = @id
  AND account_id = @author
  AND expires_at > @now
  AND removed_at IS NULL
  AND hidden_reason IS NOT NULL
  AND hidden_reason != 'child_safety';

-- name: RemoveReportedPaste :execrows
-- Runs before every delete, so a paste with an open report stays until an admin has seen it.
UPDATE paste
SET removed_at = @now
WHERE paste.id = @id
  AND paste.removed_at IS NULL
  AND (paste.evidence_until IS NOT NULL
    OR EXISTS (SELECT 1 FROM report WHERE report.paste_id = paste.id AND report.closed_at IS NULL));

-- name: DeletePasteByID :exec
DELETE FROM paste WHERE id = @id;

-- name: DeleteExpiredPastesReturningIDs :many
DELETE
FROM paste
WHERE expires_at < @timestamp
  AND evidence_until IS NULL
  AND NOT EXISTS (SELECT 1 FROM report WHERE report.paste_id = paste.id AND report.closed_at IS NULL)
RETURNING id;

-- name: ListPasteIDs :many
SELECT id FROM paste;

-- name: AddViewCount :exec
UPDATE paste
SET view_count = view_count + @count
WHERE id = @id;

-- name: OwnsPaste :one
-- A paste hidden for child safety looks gone to its author, who can't delete it either.
SELECT count(*)
FROM paste
WHERE id = @id
  AND account_id = @account_id
  AND removed_at IS NULL
  AND coalesce(hidden_reason, '') != 'child_safety';

-- name: EditPaste :execrows
UPDATE paste
SET filename          = @filename,
    detected_language = @detected_language
WHERE id = @id
  AND account_id = @account_id
  AND removed_at IS NULL
  AND hidden_reason IS NULL;

-- name: SetPasteVisibility :execrows
UPDATE paste
SET visibility = @visibility
WHERE id = @id
  AND account_id = @account_id
  AND removed_at IS NULL
  AND hidden_reason IS NULL;

-- name: ListOwnPastes :many
SELECT paste.id,
       paste.filename,
       paste.detected_language,
       paste.view_count,
       paste.expires_at,
       paste.created_at,
       paste.burn_after_read,
       paste.visibility,
       paste.hidden_reason,
       (SELECT count(*) FROM paste_share WHERE paste_share.paste_id = paste.id) AS shares
FROM paste
WHERE paste.account_id = @account_id
  AND paste.expires_at > @now
  AND paste.removed_at IS NULL
  AND coalesce(paste.hidden_reason, '') != 'child_safety'
  AND (CAST(@visibility AS text) = '' OR paste.visibility = CAST(@visibility AS text))
  AND (CAST(@search AS text) = ''
    OR paste.id = CAST(@search AS text)
    OR instr(lower(coalesce(paste.filename, '')), lower(CAST(@search AS text))) > 0)
ORDER BY paste.created_at DESC, paste.id
LIMIT @page_size OFFSET @skip;

-- name: ListPublicPastes :many
-- Leaves out burn-after-read pastes, whose filename is secret until they are read.
SELECT id, filename, detected_language, view_count, expires_at, created_at
FROM paste
WHERE account_id = @account_id
  AND expires_at > @now
  AND visibility = 'public'
  AND removed_at IS NULL
  AND hidden_reason IS NULL
  AND burn_after_read = 0
ORDER BY created_at DESC, id
LIMIT @page_size OFFSET @skip;

-- name: ListSharedPastes :many
SELECT paste.id,
       paste.filename,
       paste.detected_language,
       paste.expires_at,
       paste.burn_after_read,
       paste_share.created_at AS shared_at,
       account.username       AS author
FROM paste_share
         JOIN paste ON paste.id = paste_share.paste_id
         JOIN account ON account.id = paste.account_id
WHERE paste_share.account_id = @account_id
  AND paste.expires_at > @now
  AND paste.removed_at IS NULL
  AND paste.hidden_reason IS NULL
  AND account.deletion_due_at IS NULL
  AND account.restriction != 'suspended'
ORDER BY paste_share.created_at DESC, paste.id
LIMIT @page_size OFFSET @skip;

-- name: ListShares :many
SELECT account.username
FROM paste_share
         JOIN account ON account.id = paste_share.account_id
WHERE paste_share.paste_id = @paste_id
  AND account.deletion_due_at IS NULL
ORDER BY account.username;

-- name: SharePaste :execrows
INSERT INTO paste_share (paste_id, account_id, created_at)
SELECT paste.id, person.id, @now
FROM paste
         JOIN account AS person ON person.username = @username
WHERE paste.id = @paste_id
  AND paste.account_id = @author
  AND paste.removed_at IS NULL
  AND paste.hidden_reason IS NULL
  AND person.id != paste.account_id
  AND person.deletion_due_at IS NULL
  AND (SELECT count(*) FROM paste_share WHERE paste_share.paste_id = paste.id) < CAST(@max_people AS integer)
ON CONFLICT DO NOTHING;

-- name: UnsharePaste :exec
DELETE
FROM paste_share
WHERE paste_share.paste_id = (SELECT paste.id FROM paste WHERE paste.id = @paste_id AND paste.account_id = @author)
  AND paste_share.account_id = (SELECT account.id FROM account WHERE account.username = @username);

-- name: LeaveShare :exec
DELETE
FROM paste_share
WHERE paste_id = @paste_id
  AND account_id = @account_id;

-- name: CountLivePastes :one
SELECT count(*)
FROM paste
WHERE account_id = @account_id
  AND expires_at > @now
  AND removed_at IS NULL;
