-- +goose Up
ALTER TABLE llm_usage_attempts DROP CONSTRAINT llm_usage_attempts_task_check;
ALTER TABLE llm_usage_attempts ADD CONSTRAINT llm_usage_attempts_task_check CHECK (task IN ('explain','probe','rag_answer','code_review','question_generate'));
ALTER TABLE questions ADD COLUMN llm_request_id UUID;
ALTER TABLE questions ADD COLUMN generation_metadata JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(generation_metadata)='object');
CREATE TABLE question_generation_attempts (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 language_id INTEGER NOT NULL REFERENCES programming_languages(id),
 topic VARCHAR(100) NOT NULL,
 difficulty VARCHAR(20) NOT NULL CHECK (difficulty IN ('easy','medium','hard')),
 contract_parameter INTEGER NOT NULL CHECK (contract_parameter BETWEEN -8 AND 19),
 status VARCHAR(20) NOT NULL DEFAULT 'started' CHECK (status IN ('started','completed','failed')),
 question_id UUID,
 llm_request_id UUID,
 error_code VARCHAR(100),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 finished_at TIMESTAMPTZ,
 FOREIGN KEY(question_id,user_id) REFERENCES questions(id,requested_by) ON DELETE CASCADE,
 CHECK ((status='started')=(finished_at IS NULL)),
 CHECK (finished_at IS NULL OR finished_at>=created_at),
 CHECK ((status='completed')=(question_id IS NOT NULL)),
 CHECK (status<>'completed' OR llm_request_id IS NOT NULL),
 CHECK ((status='failed')=(error_code IS NOT NULL))
);
CREATE INDEX question_generation_attempts_user_recent_idx ON question_generation_attempts(user_id,created_at DESC);
CREATE UNIQUE INDEX question_generation_one_active_idx ON question_generation_attempts(user_id) WHERE status='started';

-- +goose Down
-- Refuse downgrade if generation history exists, even if provider calls failed.
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT 1 FROM question_generation_attempts) THEN RAISE EXCEPTION 'F7 generation history exists; downgrade refused'; END IF; END $$;
-- +goose StatementEnd
ALTER TABLE llm_usage_attempts DROP CONSTRAINT llm_usage_attempts_task_check;
ALTER TABLE llm_usage_attempts ADD CONSTRAINT llm_usage_attempts_task_check CHECK (task IN ('explain','probe','rag_answer','code_review'));
DROP TABLE question_generation_attempts;
ALTER TABLE questions DROP COLUMN llm_request_id, DROP COLUMN generation_metadata;
