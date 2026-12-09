-- +goose Up

-- Ownership constraints required for review
-- and mentor relationships.

ALTER TABLE submissions
    ADD CONSTRAINT submissions_owner_identity
    UNIQUE (id, user_id);

ALTER TABLE practice_sessions
    ADD CONSTRAINT practice_sessions_owner_identity
    UNIQUE (id, user_id);


-- ==========================================
-- 1. AI CODE REVIEWS
-- ==========================================

CREATE TABLE code_reviews (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL
        REFERENCES users(id) ON DELETE CASCADE,

    language_id INTEGER NOT NULL
        REFERENCES programming_languages(id),

    submission_id UUID,

    source_code TEXT NOT NULL
        CHECK (LENGTH(TRIM(source_code)) > 0),

    review_type VARCHAR(20) NOT NULL DEFAULT 'general'
        CHECK (review_type IN ('general', 'debug')),

    status VARCHAR(20) NOT NULL DEFAULT 'queued'
        CHECK (status IN (
            'queued', 'running', 'completed', 'failed'
        )),

    summary TEXT,

    quality_score NUMERIC(5,2)
        CHECK (quality_score BETWEEN 0 AND 100),

    time_complexity VARCHAR(100),

    space_complexity VARCHAR(100),

    ai_provider VARCHAR(100),

    ai_model VARCHAR(150),

    input_tokens BIGINT NOT NULL DEFAULT 0
        CHECK (input_tokens >= 0),

    output_tokens BIGINT NOT NULL DEFAULT 0
        CHECK (output_tokens >= 0),

    latency_ms BIGINT CHECK (latency_ms >= 0),

    error_message TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    completed_at TIMESTAMPTZ,

    CONSTRAINT review_submission_owner_fk
        FOREIGN KEY (submission_id, user_id)
        REFERENCES submissions(id, user_id)
        ON DELETE CASCADE,

    CONSTRAINT review_completion_check
        CHECK (
            (status IN ('completed', 'failed')) =
            (completed_at IS NOT NULL)
        ),

    CONSTRAINT review_summary_check
        CHECK (
            status <> 'completed' OR
            (summary IS NOT NULL AND
             LENGTH(TRIM(summary)) > 0)
        ),

    CONSTRAINT review_completion_time_check
        CHECK (
            completed_at IS NULL OR
            completed_at >= created_at
        ),

    UNIQUE (id, user_id)
);

CREATE INDEX code_reviews_user_recent_idx
    ON code_reviews(user_id, created_at DESC);

CREATE INDEX code_reviews_submission_idx
    ON code_reviews(submission_id);

CREATE INDEX code_reviews_pending_idx
    ON code_reviews(created_at)
    WHERE status = 'queued';


-- ==========================================
-- 2. LINE-LEVEL REVIEW FINDINGS
-- ==========================================

CREATE TABLE review_findings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    review_id UUID NOT NULL
        REFERENCES code_reviews(id)
        ON DELETE CASCADE,

    category VARCHAR(30) NOT NULL
        CHECK (category IN (
            'bug',
            'security',
            'performance',
            'readability',
            'maintainability',
            'complexity',
            'best_practice'
        )),

    severity VARCHAR(20) NOT NULL
        CHECK (severity IN (
            'info', 'low', 'medium', 'high', 'critical'
        )),

    title VARCHAR(200) NOT NULL,

    description TEXT NOT NULL,

    recommendation TEXT,

    start_line INTEGER CHECK (start_line > 0),

    end_line INTEGER CHECK (end_line > 0),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT finding_line_range_check
        CHECK (
            end_line IS NULL OR
            (
                start_line IS NOT NULL AND
                end_line >= start_line
            )
        ),

    UNIQUE (id, review_id)
);

CREATE INDEX review_findings_review_idx
    ON review_findings(review_id);


-- ==========================================
-- 3. AI FIXES AND VERIFICATION
-- ==========================================

CREATE TABLE review_suggestions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    review_id UUID NOT NULL
        REFERENCES code_reviews(id)
        ON DELETE CASCADE,

    finding_id UUID,

    title VARCHAR(200) NOT NULL,

    explanation TEXT NOT NULL,

    suggested_code TEXT NOT NULL
        CHECK (LENGTH(TRIM(suggested_code)) > 0),

    verification_status VARCHAR(20)
        NOT NULL DEFAULT 'unverified'
        CHECK (verification_status IN (
            'unverified', 'passed', 'failed', 'unavailable'
        )),

    tests_total INTEGER NOT NULL DEFAULT 0
        CHECK (tests_total >= 0),

    tests_passed INTEGER NOT NULL DEFAULT 0
        CHECK (
            tests_passed >= 0 AND
            tests_passed <= tests_total
        ),

    verification_details JSONB NOT NULL DEFAULT '{}',

    verified_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT suggestion_finding_identity_fk
        FOREIGN KEY (finding_id, review_id)
        REFERENCES review_findings(id, review_id)
        ON DELETE CASCADE,

    CONSTRAINT suggestion_verification_time_check
        CHECK (
            (verification_status IN ('passed', 'failed')) =
            (verified_at IS NOT NULL)
        ),

    CONSTRAINT suggestion_passed_tests_check
        CHECK (
            verification_status <> 'passed' OR
            (
                tests_total > 0 AND
                tests_passed = tests_total
            )
        ),

    CONSTRAINT suggestion_details_check
        CHECK (
            jsonb_typeof(verification_details) = 'object'
        )
);

CREATE INDEX review_suggestions_review_idx
    ON review_suggestions(review_id);

CREATE INDEX review_suggestions_finding_idx
    ON review_suggestions(finding_id);


-- ==========================================
-- 4. PERSONAL LEARNING PROGRESS
-- ==========================================

CREATE TABLE learning_progress (
    user_id UUID NOT NULL
        REFERENCES users(id) ON DELETE CASCADE,

    language_id INTEGER NOT NULL
        REFERENCES programming_languages(id),

    topic VARCHAR(100) NOT NULL
        CHECK (LENGTH(TRIM(topic)) > 0),

    independent_attempts INTEGER NOT NULL DEFAULT 0
        CHECK (independent_attempts >= 0),

    independent_accepted INTEGER NOT NULL DEFAULT 0
        CHECK (
            independent_accepted >= 0 AND
            independent_accepted <= independent_attempts
        ),

    assisted_attempts INTEGER NOT NULL DEFAULT 0
        CHECK (assisted_attempts >= 0),

    assisted_accepted INTEGER NOT NULL DEFAULT 0
        CHECK (
            assisted_accepted >= 0 AND
            assisted_accepted <= assisted_attempts
        ),

    mastery_score NUMERIC(5,2) NOT NULL DEFAULT 0
        CHECK (mastery_score BETWEEN 0 AND 100),

    last_practiced_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    PRIMARY KEY (user_id, language_id, topic)
);

CREATE INDEX learning_progress_weak_topics_idx
    ON learning_progress(user_id, mastery_score);


-- ==========================================
-- 5. PERSONAL MISTAKE NOTEBOOK
-- ==========================================

CREATE TABLE mistake_notebook (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL
        REFERENCES users(id) ON DELETE CASCADE,

    language_id INTEGER NOT NULL
        REFERENCES programming_languages(id),

    topic VARCHAR(100) NOT NULL,

    mistake_key VARCHAR(150) NOT NULL
        CHECK (LENGTH(TRIM(mistake_key)) > 0),

    title VARCHAR(200) NOT NULL,

    description TEXT NOT NULL,

    incorrect_example TEXT,

    corrected_example TEXT,

    lesson TEXT,

    occurrence_count INTEGER NOT NULL DEFAULT 1
        CHECK (occurrence_count > 0),

    status VARCHAR(20) NOT NULL DEFAULT 'active'
        CHECK (status IN (
            'active', 'improving', 'resolved'
        )),

    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    resolved_at TIMESTAMPTZ,

    CONSTRAINT mistake_seen_time_check
        CHECK (last_seen_at >= first_seen_at),

    CONSTRAINT mistake_resolution_check
        CHECK (
            (status = 'resolved') =
            (resolved_at IS NOT NULL)
        ),

    UNIQUE (user_id, language_id, mistake_key)
);

CREATE INDEX mistake_notebook_user_idx
    ON mistake_notebook(user_id, last_seen_at DESC);

CREATE INDEX mistake_notebook_recurring_idx
    ON mistake_notebook(user_id, occurrence_count DESC)
    WHERE status <> 'resolved';


-- ==========================================
-- 6. CONTEXTUAL AI MENTOR MESSAGES
-- ==========================================

CREATE TABLE mentor_messages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL
        REFERENCES users(id) ON DELETE CASCADE,

    conversation_id UUID NOT NULL,

    session_id UUID,

    review_id UUID,

    role VARCHAR(20) NOT NULL
        CHECK (role IN ('user', 'assistant')),

    content TEXT NOT NULL
        CHECK (LENGTH(TRIM(content)) > 0),

    explanation_language VARCHAR(20)
        NOT NULL DEFAULT 'english'
        CHECK (
            explanation_language IN ('english', 'telgish')
        ),

    hint_level INTEGER
        CHECK (hint_level BETWEEN 1 AND 3),

    ai_model VARCHAR(150),

    input_tokens BIGINT NOT NULL DEFAULT 0
        CHECK (input_tokens >= 0),

    output_tokens BIGINT NOT NULL DEFAULT 0
        CHECK (output_tokens >= 0),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT mentor_session_owner_fk
        FOREIGN KEY (session_id, user_id)
        REFERENCES practice_sessions(id, user_id)
        ON DELETE CASCADE,

    CONSTRAINT mentor_review_owner_fk
        FOREIGN KEY (review_id, user_id)
        REFERENCES code_reviews(id, user_id)
        ON DELETE CASCADE,

    CONSTRAINT mentor_context_check
        CHECK (
            session_id IS NULL OR review_id IS NULL
        ),

    CONSTRAINT mentor_hint_role_check
        CHECK (
            hint_level IS NULL OR role = 'assistant'
        )
);

CREATE INDEX mentor_conversation_idx
    ON mentor_messages(
        user_id, conversation_id, created_at, id
    );

CREATE INDEX mentor_session_idx
    ON mentor_messages(session_id);

CREATE INDEX mentor_review_idx
    ON mentor_messages(review_id);
