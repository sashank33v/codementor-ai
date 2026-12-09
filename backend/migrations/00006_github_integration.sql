-- +goose Up

-- ==========================================
-- 1. GITHUB ACCOUNT CONNECTIONS
-- ==========================================

CREATE TABLE github_connections (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL UNIQUE
        REFERENCES users(id) ON DELETE CASCADE,

    github_user_id BIGINT NOT NULL UNIQUE
        CHECK (github_user_id > 0),

    github_username VARCHAR(100) NOT NULL,

    avatar_url TEXT,

    access_token_ciphertext BYTEA,

    refresh_token_ciphertext BYTEA,

    encryption_key_id VARCHAR(100),

    token_expires_at TIMESTAMPTZ,

    granted_scopes TEXT[] NOT NULL
        DEFAULT ARRAY[]::TEXT[],

    status VARCHAR(20) NOT NULL DEFAULT 'active'
        CHECK (status IN (
            'active', 'expired', 'revoked'
        )),

    connected_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    last_synced_at TIMESTAMPTZ,

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT github_connection_credentials_check
        CHECK (
            status <> 'active' OR
            (
                access_token_ciphertext IS NOT NULL AND
                OCTET_LENGTH(access_token_ciphertext) > 0 AND
                encryption_key_id IS NOT NULL AND
                LENGTH(TRIM(encryption_key_id)) > 0
            )
        ),

    CONSTRAINT github_revoked_credentials_check
        CHECK (
            status <> 'revoked' OR
            (
                access_token_ciphertext IS NULL AND
                refresh_token_ciphertext IS NULL AND
                encryption_key_id IS NULL
            )
        ),

    UNIQUE (id, user_id)
);


-- ==========================================
-- 2. CONNECTED GITHUB REPOSITORIES
-- ==========================================

CREATE TABLE github_repositories (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    connection_id UUID NOT NULL,

    user_id UUID NOT NULL,

    github_repository_id BIGINT NOT NULL
        CHECK (github_repository_id > 0),

    owner_login VARCHAR(100) NOT NULL,

    repository_name VARCHAR(200) NOT NULL,

    full_name VARCHAR(300) NOT NULL,

    description TEXT,

    repository_url TEXT NOT NULL,

    default_branch VARCHAR(255) NOT NULL,

    primary_language VARCHAR(100),

    is_private BOOLEAN NOT NULL DEFAULT TRUE,

    is_archived BOOLEAN NOT NULL DEFAULT FALSE,

    is_fork BOOLEAN NOT NULL DEFAULT FALSE,

    can_push BOOLEAN NOT NULL DEFAULT FALSE,

    is_active BOOLEAN NOT NULL DEFAULT TRUE,

    last_synced_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT repository_connection_owner_fk
        FOREIGN KEY (connection_id, user_id)
        REFERENCES github_connections(id, user_id)
        ON DELETE CASCADE,

    UNIQUE (connection_id, github_repository_id),

    UNIQUE (id, connection_id, user_id)
);

CREATE INDEX github_repositories_user_idx
    ON github_repositories(user_id);

CREATE INDEX github_repositories_active_idx
    ON github_repositories(connection_id)
    WHERE is_active = TRUE;


-- ==========================================
-- 3. GITHUB ACTIVITY AND CONTRIBUTIONS
-- ==========================================

CREATE TABLE github_activity (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    connection_id UUID NOT NULL,

    user_id UUID NOT NULL,

    repository_id UUID,

    external_key VARCHAR(300) NOT NULL,

    activity_type VARCHAR(30) NOT NULL
        CHECK (activity_type IN (
            'commit',
            'pull_request',
            'contribution_day'
        )),

    title TEXT,

    activity_url TEXT,

    commit_sha VARCHAR(64),

    pull_request_number INTEGER
        CHECK (pull_request_number > 0),

    contribution_date DATE,

    contribution_count INTEGER
        CHECK (contribution_count >= 0),

    occurred_at TIMESTAMPTZ NOT NULL,

    metadata JSONB NOT NULL DEFAULT '{}'
        CHECK (jsonb_typeof(metadata) = 'object'),

    synced_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT activity_connection_owner_fk
        FOREIGN KEY (connection_id, user_id)
        REFERENCES github_connections(id, user_id)
        ON DELETE CASCADE,

    CONSTRAINT activity_repository_owner_fk
        FOREIGN KEY (
            repository_id,
            connection_id,
            user_id
        )
        REFERENCES github_repositories(
            id,
            connection_id,
            user_id
        )
        ON DELETE CASCADE,

    CONSTRAINT activity_type_fields_check
        CHECK (
            (
                activity_type = 'commit' AND
                repository_id IS NOT NULL AND
                commit_sha IS NOT NULL AND
                pull_request_number IS NULL AND
                contribution_date IS NULL AND
                contribution_count IS NULL
            )
            OR
            (
                activity_type = 'pull_request' AND
                repository_id IS NOT NULL AND
                pull_request_number IS NOT NULL AND
                commit_sha IS NULL AND
                contribution_date IS NULL AND
                contribution_count IS NULL
            )
            OR
            (
                activity_type = 'contribution_day' AND
                repository_id IS NULL AND
                commit_sha IS NULL AND
                pull_request_number IS NULL AND
                contribution_date IS NOT NULL AND
                contribution_count IS NOT NULL
            )
        ),

    UNIQUE (connection_id, external_key)
);

CREATE UNIQUE INDEX github_contribution_day_unique_idx
    ON github_activity(
        connection_id,
        contribution_date
    )
    WHERE activity_type = 'contribution_day';

CREATE INDEX github_activity_user_recent_idx
    ON github_activity(user_id, occurred_at DESC);

CREATE INDEX github_activity_repository_idx
    ON github_activity(repository_id, occurred_at DESC);


-- ==========================================
-- 4. USER-APPROVED GITHUB PUBLISHING
-- ==========================================

CREATE TABLE github_publish_jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    user_id UUID NOT NULL,

    connection_id UUID NOT NULL,

    repository_id UUID NOT NULL,

    submission_id UUID,

    publish_type VARCHAR(30) NOT NULL
        CHECK (publish_type IN (
            'solution',
            'progress',
            'weekly_summary',
            'profile_readme'
        )),

    target_branch VARCHAR(255) NOT NULL,

    target_path TEXT NOT NULL
        CHECK (LENGTH(TRIM(target_path)) > 0),

    commit_message VARCHAR(500) NOT NULL
        CHECK (LENGTH(TRIM(commit_message)) > 0),

    content TEXT NOT NULL
        CHECK (OCTET_LENGTH(content) > 0),

    idempotency_key UUID NOT NULL,

    status VARCHAR(30) NOT NULL
        DEFAULT 'pending_approval'
        CHECK (status IN (
            'pending_approval',
            'queued',
            'running',
            'succeeded',
            'failed',
            'cancelled'
        )),

    approved_at TIMESTAMPTZ,

    result_commit_sha VARCHAR(64),

    result_url TEXT,

    error_message TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    completed_at TIMESTAMPTZ,

    CONSTRAINT publish_repository_owner_fk
        FOREIGN KEY (
            repository_id,
            connection_id,
            user_id
        )
        REFERENCES github_repositories(
            id,
            connection_id,
            user_id
        )
        ON DELETE CASCADE,

    CONSTRAINT publish_submission_owner_fk
        FOREIGN KEY (submission_id, user_id)
        REFERENCES submissions(id, user_id)
        ON DELETE CASCADE,

    CONSTRAINT publish_source_check
        CHECK (
            (publish_type = 'solution') =
            (submission_id IS NOT NULL)
        ),

    CONSTRAINT publish_approval_check
        CHECK (
            (
                status = 'pending_approval' AND
                approved_at IS NULL
            )
            OR
            status = 'cancelled'
            OR
            (
                status IN (
                    'queued', 'running',
                    'succeeded', 'failed'
                )
                AND approved_at IS NOT NULL
            )
        ),

    CONSTRAINT publish_completion_check
        CHECK (
            (status IN (
                'succeeded', 'failed', 'cancelled'
            )) =
            (completed_at IS NOT NULL)
        ),

    CONSTRAINT publish_result_check
        CHECK (
            (status = 'succeeded') =
            (result_commit_sha IS NOT NULL)
        ),

    CONSTRAINT publish_time_check
        CHECK (
            (approved_at IS NULL OR
             approved_at >= created_at)
            AND
            (completed_at IS NULL OR
             completed_at >= created_at)
            AND
            (completed_at IS NULL OR
             approved_at IS NULL OR
             completed_at >= approved_at)
        ),

    UNIQUE (user_id, idempotency_key)
);

CREATE INDEX github_publish_user_recent_idx
    ON github_publish_jobs(user_id, created_at DESC);

CREATE INDEX github_publish_repository_idx
    ON github_publish_jobs(repository_id);

CREATE INDEX github_publish_submission_idx
    ON github_publish_jobs(submission_id);

CREATE INDEX github_publish_queue_idx
    ON github_publish_jobs(created_at)
    WHERE status = 'queued';
