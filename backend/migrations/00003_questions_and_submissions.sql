-- +goose Up

-- ==========================================
-- 1. AI-GENERATED QUESTIONS
-- ==========================================

CREATE TABLE questions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    requested_by UUID NOT NULL
        REFERENCES users(id) ON DELETE CASCADE,

    language_id INTEGER NOT NULL
        REFERENCES programming_languages(id),

    title VARCHAR(200) NOT NULL,

    topic VARCHAR(100) NOT NULL,

    difficulty VARCHAR(20) NOT NULL
        CHECK (difficulty IN ('easy', 'medium', 'hard')),

    description TEXT NOT NULL,

    constraints TEXT NOT NULL DEFAULT '',

    input_format TEXT NOT NULL DEFAULT '',

    output_format TEXT NOT NULL DEFAULT '',

    starter_code TEXT NOT NULL DEFAULT '',

    custom_requirements TEXT,

    generation_model VARCHAR(150) NOT NULL,

    fingerprint VARCHAR(64) NOT NULL
        CHECK (fingerprint ~ '^[0-9a-f]{64}$'),

    status VARCHAR(20) NOT NULL DEFAULT 'draft'
        CHECK (status IN (
            'draft', 'validated', 'rejected'
        )),

    validated_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT questions_validation_check
        CHECK (
            (status = 'validated') =
            (validated_at IS NOT NULL)
        ),

    CONSTRAINT questions_duplicate_check
        UNIQUE (requested_by, language_id, fingerprint),

    CONSTRAINT questions_owner_identity
        UNIQUE (id, requested_by)
);

CREATE INDEX questions_user_recent_idx
    ON questions(requested_by, created_at DESC);

CREATE INDEX questions_language_topic_idx
    ON questions(language_id, topic, difficulty);


-- ==========================================
-- 2. QUESTION TEST CASES
-- ==========================================

CREATE TABLE question_test_cases (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    question_id UUID NOT NULL
        REFERENCES questions(id) ON DELETE CASCADE,

    case_number INTEGER NOT NULL
        CHECK (case_number > 0),

    input_data TEXT NOT NULL DEFAULT '',

    expected_output TEXT NOT NULL,

    explanation TEXT,

    is_hidden BOOLEAN NOT NULL DEFAULT TRUE,

    timeout_ms INTEGER NOT NULL DEFAULT 2000
        CHECK (timeout_ms BETWEEN 100 AND 30000),

    memory_limit_mb INTEGER NOT NULL DEFAULT 128
        CHECK (memory_limit_mb BETWEEN 16 AND 1024),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (question_id, case_number),

    UNIQUE (id, question_id)
);


-- ==========================================
-- 3. REFERENCE SOLUTIONS
-- ==========================================

CREATE TABLE question_reference_solutions (
    question_id UUID PRIMARY KEY
        REFERENCES questions(id) ON DELETE CASCADE,

    source_code TEXT NOT NULL
        CHECK (LENGTH(TRIM(source_code)) > 0),

    explanation TEXT,

    time_complexity VARCHAR(100),

    space_complexity VARCHAR(100),

    is_verified BOOLEAN NOT NULL DEFAULT FALSE,

    verified_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT reference_verification_check
        CHECK (
            is_verified = (verified_at IS NOT NULL)
        )
);


-- ==========================================
-- 4. PRACTICE SESSIONS
-- ==========================================

CREATE TABLE practice_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL
        REFERENCES users(id) ON DELETE CASCADE,

    question_id UUID NOT NULL,

    mode VARCHAR(20) NOT NULL
        CHECK (mode IN ('guided', 'strict')),

    status VARCHAR(20) NOT NULL DEFAULT 'active'
        CHECK (status IN (
            'active', 'submitted',
            'abandoned', 'expired'
        )),

    hints_used INTEGER NOT NULL DEFAULT 0
        CHECK (hints_used >= 0),

    violation_count INTEGER NOT NULL DEFAULT 0
        CHECK (violation_count >= 0),

    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    expires_at TIMESTAMPTZ,

    completed_at TIMESTAMPTZ,

    CONSTRAINT session_question_owner_fk
        FOREIGN KEY (question_id, user_id)
        REFERENCES questions(id, requested_by)
        ON DELETE CASCADE,

    CONSTRAINT strict_session_deadline_check
        CHECK (
            mode <> 'strict' OR expires_at IS NOT NULL
        ),

    CONSTRAINT strict_session_hints_check
        CHECK (
            mode <> 'strict' OR hints_used = 0
        ),

    CONSTRAINT session_expiry_check
        CHECK (
            expires_at IS NULL OR expires_at > started_at
        ),

    CONSTRAINT session_completion_check
        CHECK (
            (status = 'active') =
            (completed_at IS NULL)
        ),

    CONSTRAINT session_completion_time_check
        CHECK (
            completed_at IS NULL OR
            completed_at >= started_at
        ),

    UNIQUE (id, question_id, user_id)
);

CREATE INDEX practice_sessions_user_idx
    ON practice_sessions(user_id, started_at DESC);

CREATE INDEX practice_sessions_question_idx
    ON practice_sessions(question_id);

CREATE INDEX practice_sessions_expiry_idx
    ON practice_sessions(expires_at)
    WHERE status = 'active';


-- ==========================================
-- 5. USER SUBMISSIONS
-- ==========================================

CREATE TABLE submissions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    session_id UUID NOT NULL,

    user_id UUID NOT NULL,

    question_id UUID NOT NULL,

    source_code TEXT NOT NULL
        CHECK (LENGTH(TRIM(source_code)) > 0),

    status VARCHAR(20) NOT NULL DEFAULT 'queued'
        CHECK (status IN (
            'queued', 'running', 'completed', 'failed'
        )),

    verdict VARCHAR(30)
        CHECK (verdict IN (
            'accepted',
            'wrong_answer',
            'compilation_error',
            'runtime_error',
            'time_limit_exceeded',
            'memory_limit_exceeded'
        )),

    runtime_ms BIGINT CHECK (runtime_ms >= 0),

    memory_kb BIGINT CHECK (memory_kb >= 0),

    error_message TEXT,

    submitted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    completed_at TIMESTAMPTZ,

    CONSTRAINT submission_session_identity_fk
        FOREIGN KEY (session_id, question_id, user_id)
        REFERENCES practice_sessions(
            id, question_id, user_id
        )
        ON DELETE CASCADE,

    CONSTRAINT submission_verdict_check
        CHECK (
            (status = 'completed') =
            (verdict IS NOT NULL)
        ),

    CONSTRAINT submission_completion_check
        CHECK (
            (status IN ('completed', 'failed')) =
            (completed_at IS NOT NULL)
        ),

    CONSTRAINT submission_time_check
        CHECK (
            completed_at IS NULL OR
            completed_at >= submitted_at
        ),

    UNIQUE (id, question_id)
);

CREATE INDEX submissions_user_recent_idx
    ON submissions(user_id, submitted_at DESC);

CREATE INDEX submissions_session_idx
    ON submissions(session_id, submitted_at DESC);

CREATE INDEX submissions_pending_idx
    ON submissions(submitted_at)
    WHERE status = 'queued';


-- ==========================================
-- 6. INDIVIDUAL TEST CASE RESULTS
-- ==========================================

CREATE TABLE submission_test_results (
    submission_id UUID NOT NULL,

    question_id UUID NOT NULL,

    test_case_id UUID NOT NULL,

    status VARCHAR(20) NOT NULL
        CHECK (status IN (
            'passed', 'failed', 'error', 'skipped'
        )),

    actual_output TEXT,

    runtime_ms BIGINT CHECK (runtime_ms >= 0),

    memory_kb BIGINT CHECK (memory_kb >= 0),

    error_message TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (submission_id, test_case_id),

    CONSTRAINT result_submission_question_fk
        FOREIGN KEY (submission_id, question_id)
        REFERENCES submissions(id, question_id)
        ON DELETE CASCADE,

    CONSTRAINT result_test_case_question_fk
        FOREIGN KEY (test_case_id, question_id)
        REFERENCES question_test_cases(id, question_id)
        ON DELETE CASCADE
);

CREATE INDEX submission_results_test_case_idx
    ON submission_test_results(test_case_id);
