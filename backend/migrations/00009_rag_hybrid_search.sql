-- +goose Up
CREATE INDEX knowledge_chunks_content_fts_idx ON knowledge_chunks USING gin (to_tsvector('simple', content));
ALTER TABLE llm_usage_attempts DROP CONSTRAINT llm_usage_attempts_task_check;
ALTER TABLE llm_usage_attempts ADD CONSTRAINT llm_usage_attempts_task_check CHECK (task IN ('explain','probe','rag_answer'));

-- +goose Down
-- Downgrade intentionally fails if RAG usage exists; never delete usage history automatically.
ALTER TABLE llm_usage_attempts DROP CONSTRAINT llm_usage_attempts_task_check;
ALTER TABLE llm_usage_attempts ADD CONSTRAINT llm_usage_attempts_task_check CHECK (task IN ('explain','probe'));
DROP INDEX knowledge_chunks_content_fts_idx;
