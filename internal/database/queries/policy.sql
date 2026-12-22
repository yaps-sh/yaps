-- name: SavePolicyVersion :exec
INSERT INTO policy_version (version, terms, privacy)
VALUES (@version, @terms, @privacy)
ON CONFLICT (version) DO UPDATE SET terms   = excluded.terms,
                                    privacy = excluded.privacy;

-- name: GetPolicyVersion :one
SELECT *
FROM policy_version
WHERE version = @version;

-- name: GetPolicyInForce :one
SELECT *
FROM policy_version
WHERE version <= @today
ORDER BY version DESC
LIMIT 1;

-- name: ListPolicyVersions :many
SELECT version
FROM policy_version
WHERE version <= @today
ORDER BY version DESC;

-- name: DropPlannedPolicyVersions :exec
-- Forgets versions that were announced and then replaced before they took
-- effect, so a postponed version doesn't apply on its old date.
DELETE
FROM policy_version
WHERE policy_version.version > @today
  AND policy_version.version != @latest
  AND policy_version.version NOT IN (SELECT terms_acceptance.version FROM terms_acceptance);
