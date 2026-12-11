-- +goose Up
ALTER TABLE practice_sessions ADD COLUMN f8_managed BOOLEAN NOT NULL DEFAULT FALSE;
CREATE UNIQUE INDEX practice_one_managed_active_idx ON practice_sessions(user_id) WHERE f8_managed AND status='active';
CREATE INDEX practice_managed_history_idx ON practice_sessions(user_id,started_at DESC) WHERE f8_managed;
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT 1 FROM practice_sessions WHERE f8_managed) THEN RAISE EXCEPTION 'F8 session history exists; downgrade refused'; END IF; END $$;
-- +goose StatementEnd
DROP INDEX practice_managed_history_idx;
DROP INDEX practice_one_managed_active_idx;
ALTER TABLE practice_sessions DROP COLUMN f8_managed;
