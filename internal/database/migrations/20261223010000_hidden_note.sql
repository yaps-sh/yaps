-- +goose Up
ALTER TABLE paste
    ADD COLUMN hidden_note text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE paste
    DROP COLUMN hidden_note;
