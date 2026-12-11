-- +goose Up
ALTER TABLE llm_usage_attempts DROP CONSTRAINT llm_usage_attempts_task_check;
ALTER TABLE llm_usage_attempts ADD CONSTRAINT llm_usage_attempts_task_check CHECK (task IN ('explain','probe','rag_answer','code_review','question_generate','mentor_explain','mentor_debug','mentor_hint'));
CREATE TABLE mentor_turns (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
 conversation_id UUID NOT NULL,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 language_id INTEGER NOT NULL REFERENCES programming_languages(id),
 session_id UUID,
 review_id UUID,
 kind VARCHAR(20) NOT NULL CHECK (kind IN ('explain','debug','hint')),
 explanation_language VARCHAR(20) NOT NULL CHECK (explanation_language IN ('english','telgish')),
 status VARCHAR(20) NOT NULL DEFAULT 'started' CHECK (status IN ('started','completed','failed')),
 hint_level INTEGER CHECK (hint_level BETWEEN 1 AND 3),
 llm_request_id UUID,
 metadata JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(metadata)='object'),
 error_code VARCHAR(100),
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 completed_at TIMESTAMPTZ,
 FOREIGN KEY(session_id,user_id) REFERENCES practice_sessions(id,user_id) ON DELETE CASCADE,
 FOREIGN KEY(review_id,user_id) REFERENCES code_reviews(id,user_id) ON DELETE CASCADE,
 CHECK ((kind='hint')=(session_id IS NOT NULL)),
 CHECK ((kind='hint')=(hint_level IS NOT NULL)),
 CHECK (review_id IS NULL OR kind='debug'),
 CHECK ((status='started')=(completed_at IS NULL)),
 CHECK ((status='failed')=(error_code IS NOT NULL)),
 CHECK (status<>'completed' OR llm_request_id IS NOT NULL),
 CHECK (completed_at IS NULL OR completed_at>=created_at),
 UNIQUE(id,user_id,conversation_id)
);
CREATE UNIQUE INDEX mentor_one_running_turn_idx ON mentor_turns(user_id) WHERE status='started';
CREATE INDEX mentor_turns_user_recent_idx ON mentor_turns(user_id,created_at DESC);
CREATE INDEX mentor_turns_history_idx ON mentor_turns(user_id,conversation_id,created_at,id);
ALTER TABLE mentor_messages ADD COLUMN turn_id UUID;
ALTER TABLE mentor_messages ADD CONSTRAINT mentor_message_turn_owner_fk FOREIGN KEY(turn_id,user_id,conversation_id) REFERENCES mentor_turns(id,user_id,conversation_id) ON DELETE CASCADE;
CREATE UNIQUE INDEX mentor_turn_message_role_idx ON mentor_messages(turn_id,role) WHERE turn_id IS NOT NULL;
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT 1 FROM mentor_turns) THEN RAISE EXCEPTION 'F9 mentor history exists; downgrade refused'; END IF; END $$;
-- +goose StatementEnd
ALTER TABLE llm_usage_attempts DROP CONSTRAINT llm_usage_attempts_task_check;
ALTER TABLE llm_usage_attempts ADD CONSTRAINT llm_usage_attempts_task_check CHECK (task IN ('explain','probe','rag_answer','code_review','question_generate'));
ALTER TABLE mentor_messages DROP COLUMN turn_id;
DROP TABLE mentor_turns;
