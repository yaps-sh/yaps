-- name: AdminGetPaste :one
SELECT sqlc.embed(paste), account.username
FROM paste
         LEFT JOIN account ON account.id = paste.account_id
WHERE paste.id = @id;

-- name: AdminListPastes :many
SELECT paste.id,
       paste.filename,
       paste.detected_language,
       paste.size_bytes,
       paste.view_count,
       paste.expires_at,
       paste.created_at,
       paste.burn_after_read,
       paste.visibility,
       paste.hidden_reason,
       paste.removed_at,
       paste.evidence_until,
       paste.former_author,
       account.username,
       (SELECT count(*) FROM report WHERE report.paste_id = paste.id AND report.closed_at IS NULL) AS open_reports,
       CAST(CASE CAST(@sort AS text)
                WHEN 'size' THEN paste.size_bytes
                WHEN 'views' THEN paste.view_count
                WHEN 'expiring' THEN -unixepoch(paste.expires_at)
                ELSE 0 END AS integer)                                                                  AS sort_key
FROM paste
         LEFT JOIN account ON account.id = paste.account_id
WHERE (CAST(@search AS text) = ''
    OR paste.id = CAST(@search AS text)
    OR coalesce(account.username, paste.former_author, '') = lower(CAST(@search AS text))
    OR instr(lower(coalesce(paste.filename, '')), lower(CAST(@search AS text))) > 0)
  AND (CAST(@visibility AS text) = '' OR paste.visibility = CAST(@visibility AS text))
  AND (CAST(@author AS text) = ''
    OR (CAST(@author AS text) = 'accounts' AND (paste.account_id IS NOT NULL OR paste.former_author IS NOT NULL))
    OR (CAST(@author AS text) = 'anonymous' AND paste.account_id IS NULL AND paste.former_author IS NULL))
  AND CASE CAST(@status AS text)
          WHEN 'visible' THEN paste.hidden_reason IS NULL AND paste.removed_at IS NULL
          WHEN 'hidden' THEN paste.hidden_reason IS NOT NULL
          WHEN 'reported'
              THEN EXISTS (SELECT 1 FROM report WHERE report.paste_id = paste.id AND report.closed_at IS NULL)
          WHEN 'burn' THEN paste.burn_after_read = 1
          WHEN 'evidence' THEN paste.evidence_until IS NOT NULL
          ELSE 1 END
ORDER BY sort_key DESC, paste.created_at DESC, paste.id
LIMIT @page_size OFFSET @skip;

-- name: HidePaste :execrows
UPDATE paste
SET hidden_reason = @reason,
    hidden_note   = @note
WHERE id = @id
  AND evidence_until IS NULL;

-- name: RenamePaste :execrows
UPDATE paste
SET filename = @filename
WHERE id = @id
  AND evidence_until IS NULL;

-- name: HideReportedPaste :execrows
UPDATE paste
SET hidden_reason = 'child_safety'
WHERE id = @id
  AND hidden_reason IS NULL
  AND reviewed = 0;

-- name: ShowPaste :execrows
UPDATE paste
SET hidden_reason = NULL,
    hidden_note   = '',
    reviewed      = 1
WHERE id = @id
  AND evidence_until IS NULL;

-- name: LockEvidence :execrows
UPDATE paste
SET hidden_reason  = 'child_safety',
    removed_at     = coalesce(removed_at, @now),
    evidence_until = @until
WHERE id = @id
  AND evidence_until IS NULL;

-- name: DeleteFinishedPastes :many
-- Pastes that were only kept for a report that is closed now, or as evidence whose time is up.
DELETE
FROM paste
WHERE (removed_at IS NOT NULL
    AND evidence_until IS NULL
    AND NOT EXISTS (SELECT 1 FROM report WHERE report.paste_id = paste.id AND report.closed_at IS NULL))
   OR evidence_until <= @now
RETURNING id;

-- name: CreateReport :exec
INSERT INTO report (paste_id, paste_name, author_id, reason, message, by_account, reporter_id, visitor, created_at)
VALUES (@paste_id, @paste_name, @author_id, @reason, @message, @by_account, @reporter_id, @visitor, @now);

-- name: CountOpenReports :one
SELECT count(*)
FROM report
WHERE paste_id = @paste_id
  AND closed_at IS NULL;

-- name: HasReported :one
SELECT count(*)
FROM report
WHERE paste_id = @paste_id
  AND closed_at IS NULL
  AND reason = @reason
  AND (reporter_id = @reporter_id OR visitor = @visitor);

-- name: CloseReports :execrows
UPDATE report
SET closed_at = @now,
    outcome   = @outcome
WHERE paste_id = @paste_id
  AND closed_at IS NULL;

-- name: CloseReport :execrows
UPDATE report
SET closed_at = @now,
    outcome   = @outcome
WHERE id = @id
  AND paste_id = @paste_id
  AND closed_at IS NULL;

-- name: ListReportedPastes :many
SELECT paste.id,
       paste.filename,
       paste.visibility,
       paste.hidden_reason,
       paste.removed_at,
       paste.expires_at,
       paste.former_author,
       account.username,
       CAST(max(report.reason = 'child_safety') AS integer) AS child_safety,
       CAST(max(report.created_at) AS text)                 AS reported_at,
       count(*)                                             AS reports,
       CAST(group_concat(DISTINCT report.reason) AS text)   AS reasons,
       CAST(coalesce((SELECT latest.message
                      FROM report AS latest
                      WHERE latest.paste_id = paste.id
                        AND latest.closed_at IS NULL
                        AND latest.message != ''
                      ORDER BY latest.id DESC
                      LIMIT 1), '') AS text)                AS message
FROM report
         JOIN paste ON paste.id = report.paste_id
         LEFT JOIN account ON account.id = paste.account_id
WHERE report.closed_at IS NULL
GROUP BY paste.id
ORDER BY child_safety DESC, reported_at DESC
LIMIT @page_size OFFSET @skip;

-- name: ListCompletedReports :many
-- One row for each time an admin decided about a paste, which may be gone since.
SELECT report.paste_id,
       CAST(max(report.paste_name) AS text)                                AS paste_name,
       CAST(report.closed_at AS text)                                      AS completed_at,
       CAST(report.outcome AS text)                                        AS decision,
       count(*)                                                            AS reports,
       CAST(group_concat(DISTINCT report.reason) AS text)                  AS reasons,
       CAST(EXISTS (SELECT 1 FROM paste WHERE paste.id = report.paste_id) AS integer) AS available
FROM report
WHERE report.closed_at IS NOT NULL
GROUP BY report.paste_id, report.closed_at, report.outcome
ORDER BY report.closed_at DESC, report.paste_id
LIMIT @page_size OFFSET @skip;

-- name: ListReportsOfPaste :many
SELECT sqlc.embed(report), account.username
FROM report
         LEFT JOIN account ON account.id = report.reporter_id
WHERE report.paste_id = @paste_id
ORDER BY report.created_at DESC, report.id DESC;

-- name: ListReportsAboutAccount :many
SELECT *
FROM report
WHERE author_id = @account_id
ORDER BY created_at DESC, id DESC
LIMIT @page_size;

-- name: ListReportsByAccount :many
SELECT *
FROM report
WHERE reporter_id = @account_id
ORDER BY created_at DESC, id DESC
LIMIT @page_size;

-- name: BlockContent :exec
INSERT INTO blocked_content (hash, paste_id, paste_name, reason, created_by, created_at)
VALUES (@hash, @paste_id, @paste_name, @reason, @actor, @now)
ON CONFLICT DO NOTHING;

-- name: IsContentBlocked :one
SELECT count(*)
FROM blocked_content
WHERE hash = @hash;

-- name: CountBlockedTry :exec
UPDATE blocked_content
SET tries = tries + 1
WHERE hash = @hash;

-- name: ListBlockedContent :many
SELECT *
FROM blocked_content
ORDER BY created_at DESC, hash
LIMIT @page_size;

-- name: UnblockContent :one
DELETE
FROM blocked_content
WHERE hash = @hash
RETURNING *;

-- name: BanVisitor :exec
INSERT INTO ban (visitor, reason, created_by, created_at, ends_at)
VALUES (@visitor, @reason, @actor, @now, @ends_at)
ON CONFLICT (visitor) DO UPDATE SET reason     = excluded.reason,
                                    created_by = excluded.created_by,
                                    created_at = excluded.created_at,
                                    ends_at    = excluded.ends_at,
                                    times      = ban.times + 1;

-- name: IsVisitorBanned :one
SELECT count(*)
FROM ban
WHERE visitor = @visitor
  AND (ends_at IS NULL OR ends_at > @now);

-- name: ListBans :many
SELECT *
FROM ban
ORDER BY created_at DESC, visitor
LIMIT @page_size;

-- name: UnbanVisitor :execrows
DELETE
FROM ban
WHERE visitor = @visitor;

-- name: ListLog :many
SELECT *
FROM admin_log
ORDER BY id DESC
LIMIT @page_size OFFSET @skip;

-- name: ForgetPasteVisitors :exec
UPDATE paste
SET visitor = NULL
WHERE paste.visitor IS NOT NULL
  AND paste.created_at <= @cutoff
  AND paste.evidence_until IS NULL
  AND NOT EXISTS (SELECT 1 FROM report WHERE report.paste_id = paste.id AND report.closed_at IS NULL);

-- name: ForgetReportVisitors :exec
UPDATE report
SET visitor = NULL
WHERE visitor IS NOT NULL
  AND created_at <= @cutoff
  AND closed_at IS NOT NULL;

-- name: DeleteOldReports :exec
DELETE
FROM report
WHERE closed_at <= @cutoff;

-- name: DeleteOldLog :exec
DELETE
FROM admin_log
WHERE created_at <= @cutoff;

-- name: AdminCounts :one
SELECT (SELECT count(DISTINCT report.paste_id) FROM report WHERE report.closed_at IS NULL) AS reported,
       (SELECT count(*) FROM data_request WHERE data_request.status = 'received')          AS requests;

-- name: Overview :one
SELECT (SELECT count(DISTINCT report.paste_id)
        FROM report
        WHERE report.closed_at IS NULL
          AND report.reason = 'child_safety')                                           AS child_safety,
       (SELECT count(*) FROM paste)                                                     AS pastes,
       (SELECT count(*) FROM paste WHERE paste.created_at > @since)                     AS new_pastes,
       (SELECT count(*)
        FROM paste
        WHERE paste.created_at > @since
          AND paste.account_id IS NOT NULL)                                             AS new_account_pastes,
       (SELECT count(*) FROM account)                                                   AS accounts,
       (SELECT count(*) FROM account WHERE account.created_at > @since)                 AS new_accounts,
       (SELECT count(*) FROM report WHERE report.created_at > @since)                   AS new_reports;

-- name: CountDataRequestsSince :one
SELECT count(*)
FROM data_request
WHERE account_id = @account_id
  AND created_at > @cutoff;

-- name: CreateDataRequest :exec
INSERT INTO data_request (account_id, kind, message, created_at)
VALUES (@account_id, @kind, @message, @now);

-- name: ListOwnDataRequests :many
SELECT id, kind, status, reply, created_at, closed_at, file IS NOT NULL AS has_file
FROM data_request
WHERE account_id = @account_id
ORDER BY created_at DESC, id DESC;

-- name: ListDataRequests :many
SELECT data_request.id,
       data_request.kind,
       data_request.status,
       data_request.created_at,
       account.username
FROM data_request
         JOIN account ON account.id = data_request.account_id
ORDER BY data_request.status = 'received' DESC, data_request.created_at DESC, data_request.id DESC
LIMIT @page_size;

-- name: GetDataRequest :one
SELECT data_request.id,
       data_request.account_id,
       data_request.kind,
       data_request.message,
       data_request.status,
       data_request.reply,
       data_request.created_at,
       data_request.closed_at,
       data_request.file IS NOT NULL AS has_file,
       account.username
FROM data_request
         JOIN account ON account.id = data_request.account_id
WHERE data_request.id = @id;

-- name: GetDataFile :one
SELECT file
FROM data_request
WHERE id = @id
  AND file IS NOT NULL;

-- name: GetOwnDataFile :one
SELECT file
FROM data_request
WHERE id = @id
  AND account_id = @account_id
  AND status = 'ready'
  AND file IS NOT NULL;

-- name: SetDataFile :execrows
UPDATE data_request
SET file    = @file,
    file_at = @now
WHERE id = @id
  AND status = 'received';

-- name: CloseDataRequest :execrows
UPDATE data_request
SET status    = @status,
    reply     = @reply,
    file      = CASE WHEN @status = 'ready' THEN file END,
    file_at   = @now,
    closed_at = @now
WHERE id = @id
  AND status = 'received'
  AND (@status != 'ready' OR file IS NOT NULL);

-- name: DeleteOldDataFiles :exec
UPDATE data_request
SET file = NULL
WHERE file_at <= @cutoff
  AND file IS NOT NULL;

-- name: RedoDataFiles :exec
-- A file made before a paste was held for child safety still has that paste in it.
UPDATE data_request
SET status    = 'received',
    file      = NULL,
    closed_at = NULL
WHERE account_id = (SELECT paste.account_id FROM paste WHERE paste.id = @paste_id)
  AND file IS NOT NULL;

-- name: ListPasteIDsForExport :many
-- Leaves out anything held as possible child abuse material.
SELECT id
FROM paste
WHERE account_id = @account_id
  AND removed_at IS NULL
  AND evidence_until IS NULL
  AND coalesce(hidden_reason, '') != 'child_safety'
ORDER BY created_at, id;

-- name: ListPastesOfAccount :many
SELECT paste.id,
       paste.filename,
       paste.detected_language,
       paste.size_bytes,
       paste.view_count,
       paste.visibility,
       paste.burn_after_read,
       paste.hidden_reason,
       paste.removed_at,
       paste.evidence_until,
       paste.created_at,
       paste.expires_at,
       (SELECT count(*) FROM report WHERE report.paste_id = paste.id AND report.closed_at IS NULL) AS open_reports
FROM paste
WHERE paste.account_id = @account_id
ORDER BY paste.created_at DESC, paste.id
LIMIT @page_size;
