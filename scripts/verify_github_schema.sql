\set ON_ERROR_STOP on

BEGIN;

DO $$
DECLARE
    test_user UUID;
    other_user UUID;

    test_connection UUID;
    test_repository UUID;
    test_job UUID;

    request_key UUID := gen_random_uuid();

    fake_github_id BIGINT :=
        1000000000000000 +
        FLOOR(RANDOM() * 100000000000000)::BIGINT;

BEGIN

    -- Create temporary users.

    INSERT INTO users (display_name)
    VALUES ('GitHub Schema Test User')
    RETURNING id INTO test_user;

    INSERT INTO users (display_name)
    VALUES ('Other GitHub Test User')
    RETURNING id INTO other_user;


    -- TEST 1: GitHub account connection.

    INSERT INTO github_connections (
        user_id,
        github_user_id,
        github_username,
        access_token_ciphertext,
        encryption_key_id
    )
    VALUES (
        test_user,
        fake_github_id,
        'test-github-user',
        DECODE('aabbccdd', 'hex'),
        'test-key'
    )
    RETURNING id INTO test_connection;

    RAISE NOTICE 'PASS: GitHub account connection';


    -- TEST 2: Active connection requires credentials.

    BEGIN

        INSERT INTO github_connections (
            user_id,
            github_user_id,
            github_username
        )
        VALUES (
            other_user,
            fake_github_id + 1,
            'other-test-user'
        );

        RAISE EXCEPTION
            'Active connection without credentials accepted';

    EXCEPTION
        WHEN check_violation THEN

            RAISE NOTICE
                'PASS: Credential presence protection';

    END;


    -- TEST 3: Repository metadata storage.

    INSERT INTO github_repositories (
        connection_id,
        user_id,
        github_repository_id,
        owner_login,
        repository_name,
        full_name,
        repository_url,
        default_branch,
        primary_language,
        can_push
    )
    VALUES (
        test_connection,
        test_user,
        100001,
        'test-github-user',
        'coding-practice',
        'test-github-user/coding-practice',
        'https://example.invalid/coding-practice',
        'main',
        'Go',
        TRUE
    )
    RETURNING id INTO test_repository;

    RAISE NOTICE 'PASS: Repository metadata storage';


    -- TEST 4: Repository ownership protection.

    BEGIN

        INSERT INTO github_repositories (
            connection_id,
            user_id,
            github_repository_id,
            owner_login,
            repository_name,
            full_name,
            repository_url,
            default_branch
        )
        VALUES (
            test_connection,
            other_user,
            100002,
            'test-user',
            'invalid-repository',
            'test-user/invalid-repository',
            'https://example.invalid/invalid',
            'main'
        );

        RAISE EXCEPTION
            'Cross-user repository accepted';

    EXCEPTION
        WHEN foreign_key_violation THEN

            RAISE NOTICE
                'PASS: Repository ownership protection';

    END;


    -- TEST 5: Commit, PR and contribution storage.

    INSERT INTO github_activity (
        connection_id,
        user_id,
        repository_id,
        external_key,
        activity_type,
        title,
        commit_sha,
        occurred_at
    )
    VALUES (
        test_connection,
        test_user,
        test_repository,
        'commit:100001:' || REPEAT('a', 40),
        'commit',
        'Complete Go concurrency practice',
        REPEAT('a', 40),
        NOW()
    );

    INSERT INTO github_activity (
        connection_id,
        user_id,
        repository_id,
        external_key,
        activity_type,
        title,
        pull_request_number,
        occurred_at
    )
    VALUES (
        test_connection,
        test_user,
        test_repository,
        'pr:100001:1',
        'pull_request',
        'Improve concurrency examples',
        1,
        NOW()
    );

    INSERT INTO github_activity (
        connection_id,
        user_id,
        external_key,
        activity_type,
        contribution_date,
        contribution_count,
        occurred_at
    )
    VALUES (
        test_connection,
        test_user,
        'contribution:' || CURRENT_DATE::TEXT,
        'contribution_day',
        CURRENT_DATE,
        5,
        NOW()
    );

    IF (
        SELECT COUNT(*)
        FROM github_activity
        WHERE connection_id = test_connection
    ) <> 3 THEN

        RAISE EXCEPTION 'Activity storage failed';

    END IF;

    RAISE NOTICE
        'PASS: Commit, PR and contribution storage';


    -- TEST 6: Duplicate contribution prevention.

    BEGIN

        INSERT INTO github_activity (
            connection_id,
            user_id,
            external_key,
            activity_type,
            contribution_date,
            contribution_count,
            occurred_at
        )
        VALUES (
            test_connection,
            test_user,
            'duplicate-contribution',
            'contribution_day',
            CURRENT_DATE,
            10,
            NOW()
        );

        RAISE EXCEPTION
            'Duplicate contribution day accepted';

    EXCEPTION
        WHEN unique_violation THEN

            RAISE NOTICE
                'PASS: Duplicate contribution prevention';

    END;


    -- TEST 7: Invalid activity fields rejected.

    BEGIN

        INSERT INTO github_activity (
            connection_id,
            user_id,
            repository_id,
            external_key,
            activity_type,
            occurred_at
        )
        VALUES (
            test_connection,
            test_user,
            test_repository,
            'invalid-commit',
            'commit',
            NOW()
        );

        RAISE EXCEPTION
            'Commit without SHA accepted';

    EXCEPTION
        WHEN check_violation THEN

            RAISE NOTICE
                'PASS: Activity field validation';

    END;


    -- TEST 8: Publishing requires approval.

    INSERT INTO github_publish_jobs (
        user_id,
        connection_id,
        repository_id,
        publish_type,
        target_branch,
        target_path,
        commit_message,
        content,
        idempotency_key
    )
    VALUES (
        test_user,
        test_connection,
        test_repository,
        'weekly_summary',
        'main',
        'progress/weekly-summary.md',
        'docs: publish weekly learning summary',
        '# Weekly Learning Summary',
        request_key
    )
    RETURNING id INTO test_job;

    BEGIN

        UPDATE github_publish_jobs
        SET status = 'queued'
        WHERE id = test_job;

        RAISE EXCEPTION
            'Publishing without approval accepted';

    EXCEPTION
        WHEN check_violation THEN

            RAISE NOTICE
                'PASS: Publishing approval protection';

    END;

    -- Simulate explicit user approval.

    UPDATE github_publish_jobs
    SET status = 'queued',
        approved_at = NOW()
    WHERE id = test_job;


    -- TEST 9: Publishing idempotency.

    BEGIN

        INSERT INTO github_publish_jobs (
            user_id,
            connection_id,
            repository_id,
            publish_type,
            target_branch,
            target_path,
            commit_message,
            content,
            idempotency_key
        )
        VALUES (
            test_user,
            test_connection,
            test_repository,
            'weekly_summary',
            'main',
            'progress/weekly-summary.md',
            'Duplicate publishing request',
            '# Weekly Learning Summary',
            request_key
        );

        RAISE EXCEPTION
            'Duplicate publishing job accepted';

    EXCEPTION
        WHEN unique_violation THEN

            RAISE NOTICE
                'PASS: Publishing idempotency';

    END;


    -- TEST 10: Publishing ownership protection.

    BEGIN

        INSERT INTO github_publish_jobs (
            user_id,
            connection_id,
            repository_id,
            publish_type,
            target_branch,
            target_path,
            commit_message,
            content,
            idempotency_key
        )
        VALUES (
            other_user,
            test_connection,
            test_repository,
            'progress',
            'main',
            'progress.md',
            'Unauthorized publishing request',
            '# Progress',
            gen_random_uuid()
        );

        RAISE EXCEPTION
            'Cross-user publishing accepted';

    EXCEPTION
        WHEN foreign_key_violation THEN

            RAISE NOTICE
                'PASS: Publishing ownership protection';

    END;


    -- TEST 11: Publishing result verification.

    UPDATE github_publish_jobs
    SET status = 'running'
    WHERE id = test_job;

    BEGIN

        UPDATE github_publish_jobs
        SET status = 'succeeded',
            completed_at = NOW()
        WHERE id = test_job;

        RAISE EXCEPTION
            'Successful publishing without commit SHA';

    EXCEPTION
        WHEN check_violation THEN
            NULL;
    END;

    -- Simulate a successful GitHub response.

    UPDATE github_publish_jobs
    SET status = 'succeeded',
        result_commit_sha = REPEAT('b', 40),
        result_url =
            'https://example.invalid/commit/' ||
            REPEAT('b', 40),
        completed_at = NOW()
    WHERE id = test_job;

    IF NOT EXISTS (
        SELECT 1
        FROM github_publish_jobs
        WHERE id = test_job
            AND status = 'succeeded'
            AND result_commit_sha IS NOT NULL
    ) THEN

        RAISE EXCEPTION
            'Publishing result storage failed';

    END IF;

    RAISE NOTICE
        'PASS: Publishing result verification';


    -- TEST 12: Credential revocation protection.

    BEGIN

        UPDATE github_connections
        SET status = 'revoked'
        WHERE id = test_connection;

        RAISE EXCEPTION
            'Revoked connection retained credentials';

    EXCEPTION
        WHEN check_violation THEN
            NULL;
    END;

    UPDATE github_connections
    SET status = 'revoked',
        access_token_ciphertext = NULL,
        refresh_token_ciphertext = NULL,
        encryption_key_id = NULL,
        token_expires_at = NULL
    WHERE id = test_connection;

    IF NOT EXISTS (
        SELECT 1
        FROM github_connections
        WHERE id = test_connection
            AND status = 'revoked'
            AND access_token_ciphertext IS NULL
            AND refresh_token_ciphertext IS NULL
    ) THEN

        RAISE EXCEPTION
            'Credential revocation failed';

    END IF;

    RAISE NOTICE
        'PASS: Credential revocation protection';


    RAISE NOTICE
        'ALL 12 GITHUB SCHEMA TESTS PASSED';

END;
$$;

ROLLBACK;
