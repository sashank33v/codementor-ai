-- +goose Up
ALTER TABLE llm_usage_attempts DROP CONSTRAINT llm_usage_attempts_task_check;
ALTER TABLE llm_usage_attempts ADD CONSTRAINT llm_usage_attempts_task_check CHECK (task IN ('explain','probe','rag_answer','code_review'));
ALTER TABLE code_reviews ADD COLUMN llm_request_id UUID;
ALTER TABLE code_reviews ADD COLUMN review_metadata JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(review_metadata)='object');
CREATE INDEX code_reviews_llm_request_idx ON code_reviews(llm_request_id) WHERE llm_request_id IS NOT NULL;
-- +goose Down
-- Refuse downgrade if code-review usage exists (no usage deletion).
ALTER TABLE llm_usage_attempts DROP CONSTRAINT llm_usage_attempts_task_check;
ALTER TABLE llm_usage_attempts ADD CONSTRAINT llm_usage_attempts_task_check CHECK (task IN ('explain','probe','rag_answer'));
DROP INDEX code_reviews_llm_request_idx;
ALTER TABLE code_reviews DROP COLUMN llm_request_id, DROP COLUMN review_metadata;
