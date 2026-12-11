-- +goose Up
-- When the current OAuth grant was stored. A needs_reauth report shortly
-- after is ignored: it comes from a refresh that raced a newer token.
-- updated_at cannot serve: config and sync writes bump it too.
ALTER TABLE external_accounts ADD COLUMN token_stored_at timestamptz;

-- +goose Down
ALTER TABLE external_accounts DROP COLUMN token_stored_at;
