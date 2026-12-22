-- +goose Up
CREATE TABLE account
(
    -- Random, and also what passkeys are tied to, so a username can change.
    id                text PRIMARY KEY NOT NULL,
    username          text             NOT NULL UNIQUE,
    created_at        text             NOT NULL,
    deletion_due_at   text,
    -- The effective date of the terms the person accepted last.
    terms_version     text,
    terms_accepted_at text
);

CREATE INDEX account_deletion_due_at_idx ON account (deletion_due_at) WHERE deletion_due_at IS NOT NULL;

CREATE TABLE passkey
(
    id           text PRIMARY KEY NOT NULL,
    account_id   text             NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    name         text             NOT NULL,
    -- The webauthn library's credential record as JSON. It holds a public key, no secrets.
    credential   text             NOT NULL,
    created_at   text             NOT NULL,
    last_used_at text
);

CREATE INDEX passkey_account_id_idx ON passkey (account_id);

CREATE TABLE recovery_code
(
    account_id text NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    -- SHA-256. A code is random and too long to guess, so it needs no salt or slow hash.
    code_hash  text NOT NULL,
    PRIMARY KEY (account_id, code_hash)
);

CREATE TABLE session
(
    id           integer PRIMARY KEY,
    token_hash   text    NOT NULL UNIQUE,
    account_id   text    NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    device       text    NOT NULL,
    created_at   text    NOT NULL,
    last_used_at text    NOT NULL,
    confirmed_at text    NOT NULL,
    -- Set after using a recovery code, until a passkey is added.
    recovering   integer NOT NULL
);

CREATE INDEX session_account_id_idx ON session (account_id);

ALTER TABLE paste
    ADD COLUMN account_id text REFERENCES account (id) ON DELETE CASCADE;

ALTER TABLE paste
    ADD COLUMN visibility text NOT NULL DEFAULT 'unlisted' CHECK (visibility IN ('private', 'unlisted', 'public'));

CREATE INDEX paste_account_id_idx ON paste (account_id, created_at) WHERE account_id IS NOT NULL;

CREATE TABLE paste_share
(
    paste_id   text NOT NULL REFERENCES paste (id) ON DELETE CASCADE,
    account_id text NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    created_at text NOT NULL,
    PRIMARY KEY (paste_id, account_id)
);

CREATE INDEX paste_share_account_id_idx ON paste_share (account_id);

-- +goose Down
DROP TABLE paste_share;
DROP INDEX paste_account_id_idx;
ALTER TABLE paste
    DROP COLUMN visibility;
ALTER TABLE paste
    DROP COLUMN account_id;
DROP TABLE session;
DROP TABLE recovery_code;
DROP TABLE passkey;
DROP TABLE account;
