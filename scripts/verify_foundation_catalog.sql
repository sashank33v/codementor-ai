\set ON_ERROR_STOP on

DO $$
DECLARE
    expected_tables TEXT[] := ARRAY[
        'goose_db_version',
        'users',
        'programming_languages',
        'language_capabilities',
        'user_preferences',
        'questions',
        'question_test_cases',
        'question_reference_solutions',
        'practice_sessions',
        'submissions',
        'submission_test_results',
        'code_reviews',
        'review_findings',
        'review_suggestions',
        'learning_progress',
        'mistake_notebook',
        'mentor_messages',
        'embedding_models',
        'knowledge_sources',
        'knowledge_documents',
        'knowledge_chunks',
        'review_citations',
        'github_connections',
        'github_repositories',
        'github_activity',
        'github_publish_jobs',
        'auth_sessions',
        'auth_refresh_tokens',
        'llm_usage_attempts',
        'question_generation_attempts',
        'mentor_turns'
    ];

    actual_tables TEXT[];

    applied_versions BIGINT[];

BEGIN

    -- TEST 1: Verify isolated database identity.

    IF current_database() !~
        '^codementor_verify_[0-9]+_[0-9]+$'
    THEN
        RAISE EXCEPTION
            'Unexpected database: %',
            current_database();
    END IF;

    RAISE NOTICE
        'PASS: Isolated verification database';


    -- TEST 2: Verify all expected tables.

    SELECT ARRAY_AGG(name ORDER BY name)
    INTO expected_tables
    FROM UNNEST(expected_tables) AS t(name);

    SELECT ARRAY_AGG(
        tablename::TEXT ORDER BY tablename::TEXT
    )
    INTO actual_tables
    FROM pg_tables
    WHERE schemaname = 'public';

    IF actual_tables IS NULL
        OR CARDINALITY(actual_tables) <>
           CARDINALITY(expected_tables)
        OR NOT (actual_tables @> expected_tables)
        OR NOT (expected_tables @> actual_tables)
    THEN
        RAISE EXCEPTION
            'Unexpected table catalog: %',
            actual_tables;
    END IF;

    RAISE NOTICE
        'PASS: All 31 database tables verified';


    -- TEST 3: Verify migration history.

    SELECT ARRAY_AGG(
        version_id::BIGINT ORDER BY version_id
    )
    INTO applied_versions
    FROM goose_db_version
    WHERE is_applied = TRUE;

    IF applied_versions IS DISTINCT FROM
        ARRAY[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14]::BIGINT[]
        OR (SELECT COUNT(*) FROM goose_db_version) <> 15
    THEN
        RAISE EXCEPTION
            'Incorrect migration history: %',
            applied_versions;
    END IF;

    RAISE NOTICE
        'PASS: Migration versions 1 through 14';


    -- TEST 4: Verify constraints and indexes.

    IF EXISTS (
        SELECT 1
        FROM pg_constraint c
        JOIN pg_namespace n
            ON n.oid = c.connamespace
        WHERE n.nspname = 'public'
            AND NOT c.convalidated
    ) THEN
        RAISE EXCEPTION
            'Unvalidated constraints detected';
    END IF;

    IF EXISTS (
        SELECT 1
        FROM pg_index i
        JOIN pg_class t
            ON t.oid = i.indrelid
        JOIN pg_namespace n
            ON n.oid = t.relnamespace
        WHERE n.nspname = 'public'
            AND (
                NOT i.indisvalid OR
                NOT i.indisready
            )
    ) THEN
        RAISE EXCEPTION
            'Invalid database indexes detected';
    END IF;

    RAISE NOTICE
        'PASS: Constraint and index validity';


    -- TEST 5: Verify pgvector and HNSW index.

    IF NOT EXISTS (
        SELECT 1
        FROM pg_extension
        WHERE extname = 'vector'
    ) THEN
        RAISE EXCEPTION 'pgvector missing';
    END IF;

    IF NOT EXISTS (
        SELECT 1
        FROM pg_indexes
        WHERE schemaname = 'public'
            AND tablename = 'knowledge_chunks'
            AND indexname =
                'knowledge_chunks_embedding_hnsw_idx'
            AND indexdef LIKE '%USING hnsw%'
            AND indexdef LIKE '%vector_cosine_ops%'
    ) THEN
        RAISE EXCEPTION 'HNSW index missing';
    END IF;

    RAISE NOTICE
        'PASS: pgvector and HNSW index';


    -- TEST 6: Verify language seed data.

    IF (
        SELECT ARRAY_AGG(slug::TEXT ORDER BY slug::TEXT)
        FROM programming_languages
    ) IS DISTINCT FROM ARRAY[
        'bash', 'c', 'cpp', 'csharp',
        'go', 'java', 'javascript', 'kotlin',
        'php', 'python', 'ruby', 'rust',
        'sql', 'swift', 'typescript'
    ]::TEXT[] THEN
        RAISE EXCEPTION
            'Incorrect programming language catalog';
    END IF;

    IF (
        SELECT COUNT(*) FROM language_capabilities
    ) <> 15 THEN
        RAISE EXCEPTION
            'Missing language capabilities';
    END IF;

    IF EXISTS (
        SELECT 1
        FROM language_capabilities
        WHERE review_enabled
            OR generation_enabled
            OR execution_enabled
            OR testing_enabled
    ) THEN
        RAISE EXCEPTION
            'Unverified language capabilities enabled';
    END IF;

    RAISE NOTICE
        'PASS: Language catalog and safe defaults';


    RAISE NOTICE
        'ALL 6 DATABASE CATALOG TESTS PASSED';

END;
$$;
