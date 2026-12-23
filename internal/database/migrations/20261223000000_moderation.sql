-- +goose Up
ALTER TABLE account
    ADD COLUMN is_admin integer NOT NULL DEFAULT 0;

-- 'sign_in' only stops the person from signing in. 'suspended' hides their pastes too.
ALTER TABLE account
    ADD COLUMN restriction text NOT NULL DEFAULT '' CHECK (restriction IN ('', 'sign_in', 'suspended'));

-- Set when an admin deleted the account, so only an admin can restore it.
ALTER TABLE account
    ADD COLUMN deleted_by_admin integer NOT NULL DEFAULT 0;

-- Links that work once: becoming an admin, joining with an invite, and getting back into an account.
CREATE TABLE link
(
    id         integer PRIMARY KEY,
    token_hash text NOT NULL UNIQUE,
    kind       text NOT NULL CHECK (kind IN ('admin', 'invite', 'recovery')),
    -- Who a recovery link is for.
    account_id text REFERENCES account (id) ON DELETE CASCADE,
    created_by text NOT NULL,
    created_at text NOT NULL,
    expires_at text NOT NULL,
    used_by    text
);

-- A hidden paste keeps its reason here.
ALTER TABLE paste
    ADD COLUMN hidden_reason text;

-- What an admin wrote for the author, when no reason fits.
ALTER TABLE paste
    ADD COLUMN hidden_note text NOT NULL DEFAULT '';

-- An admin checked this paste and showed it again, so a report doesn't hide it anymore.
ALTER TABLE paste
    ADD COLUMN reviewed integer NOT NULL DEFAULT 0;

-- Deleted or burned while a report was open. Only admins can see it, until the report is closed.
ALTER TABLE paste
    ADD COLUMN removed_at text;

-- Kept for the authorities. Nothing can delete it before this date.
ALTER TABLE paste
    ADD COLUMN evidence_until text;

-- Keyed hash of the IP address that made a paste without an account.
ALTER TABLE paste
    ADD COLUMN visitor text;

-- The username of a deleted account, on pastes that outlive it.
ALTER TABLE paste
    ADD COLUMN former_author text;

CREATE INDEX paste_created_at_idx ON paste (created_at);

CREATE TABLE report
(
    id          integer PRIMARY KEY,
    -- No foreign key: the record outlives the paste.
    paste_id    text NOT NULL,
    paste_name  text NOT NULL,
    author_id   text REFERENCES account (id) ON DELETE SET NULL,
    reason      text NOT NULL,
    message     text NOT NULL,
    by_account  integer NOT NULL,
    -- Null once the reporter's account is deleted.
    reporter_id text REFERENCES account (id) ON DELETE SET NULL,
    visitor     text,
    created_at  text NOT NULL,
    closed_at   text,
    outcome     text CHECK (outcome IN ('dismissed', 'resolved', 'hidden', 'removed', 'evidence'))
);

CREATE INDEX report_paste_id_idx ON report (paste_id);
CREATE INDEX report_author_id_idx ON report (author_id) WHERE author_id IS NOT NULL;
CREATE INDEX report_reporter_id_idx ON report (reporter_id) WHERE reporter_id IS NOT NULL;

CREATE TABLE blocked_content
(
    -- SHA-256 of the exact text.
    hash       text PRIMARY KEY NOT NULL,
    paste_id   text             NOT NULL,
    paste_name text             NOT NULL,
    reason     text             NOT NULL,
    created_by text             NOT NULL,
    created_at text             NOT NULL,
    tries      integer          NOT NULL DEFAULT 0
);

CREATE TABLE ban
(
    visitor    text PRIMARY KEY NOT NULL,
    reason     text             NOT NULL,
    created_by text             NOT NULL,
    created_at text             NOT NULL,
    -- Null means it never ends.
    ends_at    text,
    times      integer          NOT NULL DEFAULT 1
);

CREATE TABLE admin_log
(
    id         integer PRIMARY KEY,
    created_at text NOT NULL,
    -- A username as it was then, or empty for YAPS itself.
    actor      text NOT NULL,
    action     text NOT NULL,
    subject    text NOT NULL,
    detail     text NOT NULL
);

CREATE TABLE data_request
(
    id         integer PRIMARY KEY,
    account_id text NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('copy', 'correction', 'deletion', 'other')),
    message    text NOT NULL,
    status     text NOT NULL DEFAULT 'received' CHECK (status IN ('received', 'ready', 'closed')),
    reply      text NOT NULL DEFAULT '',
    file       blob,
    file_at    text,
    created_at text NOT NULL,
    closed_at  text
);

CREATE INDEX data_request_account_id_idx ON data_request (account_id);

-- +goose Down
DROP TABLE data_request;
DROP TABLE admin_log;
DROP TABLE ban;
DROP TABLE blocked_content;
DROP TABLE report;
DROP INDEX paste_created_at_idx;
ALTER TABLE paste
    DROP COLUMN former_author;
ALTER TABLE paste
    DROP COLUMN visitor;
ALTER TABLE paste
    DROP COLUMN evidence_until;
ALTER TABLE paste
    DROP COLUMN removed_at;
ALTER TABLE paste
    DROP COLUMN reviewed;
ALTER TABLE paste
    DROP COLUMN hidden_note;
ALTER TABLE paste
    DROP COLUMN hidden_reason;
DROP TABLE link;
ALTER TABLE account
    DROP COLUMN deleted_by_admin;
ALTER TABLE account
    DROP COLUMN restriction;
ALTER TABLE account
    DROP COLUMN is_admin;
