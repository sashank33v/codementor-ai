-- +goose Up
CREATE TABLE llm_usage_attempts (
    request_id UUID NOT NULL,
    attempt_number INTEGER NOT NULL CHECK (attempt_number BETWEEN 1 AND 3),
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    task VARCHAR(30) NOT NULL CHECK (task IN ('explain','probe')),
    prompt_version VARCHAR(30) NOT NULL,
    provider VARCHAR(20) NOT NULL CHECK (provider IN ('gemini','groq','ollama')),
    model VARCHAR(150) NOT NULL,
    input_bytes INTEGER NOT NULL CHECK (input_bytes >= 0),
    context_bytes INTEGER NOT NULL CHECK (context_bytes >= 0),
    system_bytes INTEGER NOT NULL CHECK (system_bytes >= 0),
    max_output_tokens INTEGER NOT NULL CHECK (max_output_tokens BETWEEN 64 AND 2048),
    status VARCHAR(20) NOT NULL DEFAULT 'started' CHECK (status IN ('started','success','failed')),
    error_code VARCHAR(50),
    input_tokens BIGINT CHECK (input_tokens >= 0),
    output_tokens BIGINT CHECK (output_tokens >= 0),
    total_tokens BIGINT CHECK (total_tokens >= 0),
    reasoning_tokens BIGINT CHECK (reasoning_tokens >= 0),
    cached_input_tokens BIGINT CHECK (cached_input_tokens >= 0),
    latency_ms BIGINT CHECK (latency_ms >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ,
    PRIMARY KEY (request_id, attempt_number),
    CHECK ((status = 'started') = (completed_at IS NULL)),
    CHECK ((status = 'failed') = (error_code IS NOT NULL))
);
CREATE INDEX llm_usage_created_idx ON llm_usage_attempts(created_at);
CREATE INDEX llm_usage_user_recent_idx ON llm_usage_attempts(user_id, created_at DESC);
