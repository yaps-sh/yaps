-- +goose Up
-- SQLite can't change a CHECK, so the table is made again.
CREATE TABLE report_new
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
    outcome     text CHECK (outcome IN ('dismissed', 'hidden', 'removed', 'evidence', 'resolved'))
);

INSERT INTO report_new (id, paste_id, paste_name, author_id, reason, message, by_account, reporter_id, visitor, created_at, closed_at, outcome)
SELECT id, paste_id, paste_name, author_id, reason, message, by_account, reporter_id, visitor, created_at, closed_at, outcome
FROM report;

DROP TABLE report;
ALTER TABLE report_new RENAME TO report;

CREATE INDEX report_paste_id_idx ON report (paste_id);
CREATE INDEX report_author_id_idx ON report (author_id) WHERE author_id IS NOT NULL;
CREATE INDEX report_reporter_id_idx ON report (reporter_id) WHERE reporter_id IS NOT NULL;

-- +goose Down
UPDATE report
SET outcome = 'dismissed'
WHERE outcome = 'resolved';
