\set ON_ERROR_STOP on

BEGIN;

DO $$
DECLARE
    test_user UUID;
    other_user UUID;
    test_language INTEGER;
    test_question UUID;
    test_session UUID;
    test_submission UUID;
    test_review UUID;
    other_review UUID;
    test_finding UUID;
    test_suggestion UUID;
    test_conversation UUID := gen_random_uuid();
BEGIN

    -- Create temporary test users.

    INSERT INTO users (display_name)
    VALUES ('Review Schema Test User')
    RETURNING id INTO test_user;

    INSERT INTO users (display_name)
    VALUES ('Other Review Test User')
    RETURNING id INTO other_user;

    SELECT id INTO STRICT test_language
    FROM programming_languages
    WHERE slug = 'go';


    -- TEST 1: Standalone code review creation.

    INSERT INTO code_reviews (
        user_id,
        language_id,
        source_code,
        status,
        summary,
        quality_score,
        time_complexity,
        space_complexity,
        ai_provider,
        ai_model,
        input_tokens,
        output_tokens,
        completed_at
    )
    VALUES (
        test_user,
        test_language,
        'go processTask()',
        'completed',
        'Missing goroutine synchronization',
        70,
        'O(1)',
        'O(1)',
        'test-provider',
        'test-model',
        100,
        50,
        NOW()
    )
    RETURNING id INTO test_review;

    RAISE NOTICE 'PASS: Code review creation';


    -- TEST 2: Invalid quality score rejected.

    BEGIN

        UPDATE code_reviews
        SET quality_score = 150
        WHERE id = test_review;

        RAISE EXCEPTION 'Invalid score accepted';

    EXCEPTION
        WHEN check_violation THEN
            RAISE NOTICE 'PASS: Quality score protection';
    END;


    -- TEST 3: Create line-level finding.

    INSERT INTO review_findings (
        review_id,
        category,
        severity,
        title,
        description,
        start_line,
        end_line
    )
    VALUES (
        test_review,
        'bug',
        'high',
        'Missing synchronization',
        'Main may exit before goroutine finishes',
        1,
        1
    )
    RETURNING id INTO test_finding;

    RAISE NOTICE 'PASS: Line-level finding creation';


    -- TEST 4: Invalid line range rejected.

    BEGIN

        UPDATE review_findings
        SET start_line = 10,
            end_line = 2
        WHERE id = test_finding;

        RAISE EXCEPTION 'Invalid line range accepted';

    EXCEPTION
        WHEN check_violation THEN
            RAISE NOTICE 'PASS: Line range protection';
    END;


    -- TEST 5: Create and verify AI suggestion.

    INSERT INTO review_suggestions (
        review_id,
        finding_id,
        title,
        explanation,
        suggested_code
    )
    VALUES (
        test_review,
        test_finding,
        'Use WaitGroup',
        'Wait for the goroutine before exiting',
        'wg.Add(1)'
    )
    RETURNING id INTO test_suggestion;

    -- Simulate successful sandbox verification.

    UPDATE review_suggestions
    SET verification_status = 'passed',
        tests_total = 5,
        tests_passed = 5,
        verified_at = NOW()
    WHERE id = test_suggestion;

    IF NOT EXISTS (
        SELECT 1 FROM review_suggestions
        WHERE id = test_suggestion
            AND verification_status = 'passed'
            AND tests_passed = 5
    ) THEN
        RAISE EXCEPTION 'Suggestion verification failed';
    END IF;

    RAISE NOTICE 'PASS: Suggestion verification storage';


    -- TEST 6: False verification rejected.

    BEGIN

        UPDATE review_suggestions
        SET tests_total = 5,
            tests_passed = 2
        WHERE id = test_suggestion;

        RAISE EXCEPTION 'False verification accepted';

    EXCEPTION
        WHEN check_violation THEN
            RAISE NOTICE 'PASS: Verification result protection';
    END;


    -- TEST 7: Prevent cross-review findings.

    INSERT INTO code_reviews (
        user_id,
        language_id,
        source_code
    )
    VALUES (
        other_user,
        test_language,
        'fmt.Println("Hello")'
    )
    RETURNING id INTO other_review;

    BEGIN

        INSERT INTO review_suggestions (
            review_id,
            finding_id,
            title,
            explanation,
            suggested_code
        )
        VALUES (
            other_review,
            test_finding,
            'Invalid suggestion',
            'Finding belongs to another review',
            'test code'
        );

        RAISE EXCEPTION 'Cross-review finding accepted';

    EXCEPTION
        WHEN foreign_key_violation THEN
            RAISE NOTICE 'PASS: Review finding identity protection';
    END;


    -- TEST 8: Independent and assisted progress.

    INSERT INTO learning_progress (
        user_id,
        language_id,
        topic,
        independent_attempts,
        independent_accepted,
        assisted_attempts,
        assisted_accepted,
        mastery_score
    )
    VALUES (
        test_user,
        test_language,
        'concurrency',
        10,
        5,
        10,
        9,
        50
    );

    IF NOT EXISTS (
        SELECT 1 FROM learning_progress
        WHERE user_id = test_user
            AND language_id = test_language
            AND topic = 'concurrency'
            AND independent_accepted = 5
            AND assisted_accepted = 9
    ) THEN
        RAISE EXCEPTION 'Progress storage failed';
    END IF;

    RAISE NOTICE 'PASS: Independent and assisted progress';


    -- TEST 9: Invalid progress counters rejected.

    BEGIN

        UPDATE learning_progress
        SET independent_accepted = 20
        WHERE user_id = test_user
            AND language_id = test_language
            AND topic = 'concurrency';

        RAISE EXCEPTION 'Invalid progress accepted';

    EXCEPTION
        WHEN check_violation THEN
            RAISE NOTICE 'PASS: Progress counter protection';
    END;


    -- TEST 10: Recurring mistake tracking.

    INSERT INTO mistake_notebook (
        user_id,
        language_id,
        topic,
        mistake_key,
        title,
        description
    )
    VALUES (
        test_user,
        test_language,
        'concurrency',
        'missing-waitgroup-done',
        'Missing WaitGroup.Done',
        'Goroutine completion is not recorded'
    );

    INSERT INTO mistake_notebook (
        user_id,
        language_id,
        topic,
        mistake_key,
        title,
        description
    )
    VALUES (
        test_user,
        test_language,
        'concurrency',
        'missing-waitgroup-done',
        'Missing WaitGroup.Done',
        'Repeated synchronization mistake'
    )
    ON CONFLICT (user_id, language_id, mistake_key)
    DO UPDATE SET
        occurrence_count =
            mistake_notebook.occurrence_count + 1,
        last_seen_at = NOW(),
        status = 'active',
        resolved_at = NULL;

    IF NOT EXISTS (
        SELECT 1 FROM mistake_notebook
        WHERE user_id = test_user
            AND language_id = test_language
            AND mistake_key = 'missing-waitgroup-done'
            AND occurrence_count = 2
    ) THEN
        RAISE EXCEPTION 'Mistake recurrence tracking failed';
    END IF;

    RAISE NOTICE 'PASS: Recurring mistake tracking';


    -- TEST 11: Mentor messages and ownership.

    INSERT INTO mentor_messages (
        user_id,
        conversation_id,
        review_id,
        role,
        content
    )
    VALUES (
        test_user,
        test_conversation,
        test_review,
        'user',
        'How can I fix this goroutine?'
    );

    INSERT INTO mentor_messages (
        user_id,
        conversation_id,
        review_id,
        role,
        content,
        explanation_language,
        hint_level
    )
    VALUES (
        test_user,
        test_conversation,
        test_review,
        'assistant',
        'WaitGroup use cheyyi',
        'telgish',
        1
    );

    IF (
        SELECT COUNT(*)
        FROM mentor_messages
        WHERE user_id = test_user
            AND conversation_id = test_conversation
    ) <> 2 THEN
        RAISE EXCEPTION 'Mentor message storage failed';
    END IF;

    BEGIN

        INSERT INTO mentor_messages (
            user_id,
            conversation_id,
            review_id,
            role,
            content
        )
        VALUES (
            other_user,
            gen_random_uuid(),
            test_review,
            'user',
            'Unauthorized review access'
        );

        RAISE EXCEPTION 'Cross-user mentor context accepted';

    EXCEPTION
        WHEN foreign_key_violation THEN
            RAISE NOTICE 'PASS: Mentor history and ownership';
    END;


    -- TEST 12: Submission ownership protection.

    INSERT INTO questions (
        requested_by,
        language_id,
        title,
        topic,
        difficulty,
        description,
        generation_model,
        fingerprint,
        status,
        validated_at
    )
    VALUES (
        test_user,
        test_language,
        'Test Goroutine',
        'concurrency',
        'easy',
        'Create a goroutine',
        'test-model',
        REPEAT('a', 64),
        'validated',
        NOW()
    )
    RETURNING id INTO test_question;

    INSERT INTO practice_sessions (
        user_id,
        question_id,
        mode
    )
    VALUES (
        test_user,
        test_question,
        'guided'
    )
    RETURNING id INTO test_session;

    INSERT INTO submissions (
        session_id,
        user_id,
        question_id,
        source_code
    )
    VALUES (
        test_session,
        test_user,
        test_question,
        'go processTask()'
    )
    RETURNING id INTO test_submission;

    UPDATE code_reviews
    SET submission_id = test_submission
    WHERE id = test_review;

    BEGIN

        INSERT INTO code_reviews (
            user_id,
            language_id,
            submission_id,
            source_code
        )
        VALUES (
            other_user,
            test_language,
            test_submission,
            'go processTask()'
        );

        RAISE EXCEPTION 'Cross-user submission review accepted';

    EXCEPTION
        WHEN foreign_key_violation THEN
            RAISE NOTICE 'PASS: Submission review ownership';
    END;

    RAISE NOTICE 'ALL 12 REVIEW SCHEMA TESTS PASSED';

END;
$$;

ROLLBACK;
