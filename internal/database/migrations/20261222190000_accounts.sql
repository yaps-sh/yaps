-- +goose Up
CREATE TABLE account
(
    -- Random, and also what passkeys are tied to, so a username can change.
    id              text PRIMARY KEY NOT NULL,
    username        text             NOT NULL UNIQUE,
    created_at      text             NOT NULL,
    -- Set while the account waits to be deleted.
    deletion_due_at text
);

CREATE INDEX account_deletion_due_at_idx ON account (deletion_due_at) WHERE deletion_due_at IS NOT NULL;

CREATE TABLE passkey
(
    -- The credential ID in base64url.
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
    token_hash   text NOT NULL UNIQUE,
    account_id   text NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    device       text NOT NULL,
    created_at   text NOT NULL,
    last_used_at text NOT NULL,
    -- When the person last proved who they are.
    confirmed_at text NOT NULL,
    -- How long someone who used a recovery code has to add a new passkey.
    recovering_until text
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

CREATE TABLE policy_version
(
    -- The date it takes effect, like 2027-01-31.
    version text PRIMARY KEY NOT NULL,
    -- Markdown, kept so the version someone accepted stays readable.
    terms   text             NOT NULL,
    privacy text             NOT NULL
);

CREATE TABLE terms_acceptance
(
    account_id  text NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    version     text NOT NULL,
    accepted_at text NOT NULL,
    PRIMARY KEY (account_id, version)
);

-- +goose Down
DROP TABLE terms_acceptance;
DROP TABLE policy_version;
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
