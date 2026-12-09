\set ON_ERROR_STOP on

BEGIN;

DO $$
DECLARE
    test_user UUID;
    other_user UUID;
    test_language INTEGER;
    test_question UUID;
    other_question UUID;
    visible_case UUID;
    hidden_case UUID;
    unrelated_case UUID;
    test_session UUID;
    test_submission UUID;
    test_fingerprint TEXT;
BEGIN

    -- Create temporary test users.

    INSERT INTO users (email, display_name)
    VALUES (
        gen_random_uuid()::TEXT || '@example.invalid',
        'Question Schema Test'
    )
    RETURNING id INTO test_user;

    INSERT INTO users (display_name)
    VALUES ('Other Schema Test User')
    RETURNING id INTO other_user;

    SELECT id INTO STRICT test_language
    FROM programming_languages
    WHERE slug = 'python';

    test_fingerprint :=
        REPLACE(gen_random_uuid()::TEXT, '-', '') ||
        REPLACE(gen_random_uuid()::TEXT, '-', '');


    -- TEST 1: Create AI-generated question.

    INSERT INTO questions (
        requested_by,
        language_id,
        title,
        topic,
        difficulty,
        description,
        generation_model,
        fingerprint
    )
    VALUES (
        test_user,
        test_language,
        'Sum Two Integers',
        'Arithmetic',
        'easy',
        'Read two integers and print their sum.',
        'test-model',
        test_fingerprint
    )
    RETURNING id INTO test_question;

    IF NOT EXISTS (
        SELECT 1 FROM questions
        WHERE id = test_question
            AND status = 'draft'
    ) THEN
        RAISE EXCEPTION 'Question creation failed';
    END IF;

    RAISE NOTICE 'PASS: AI question creation';


    -- TEST 2: Duplicate fingerprint prevention.

    BEGIN
        INSERT INTO questions (
            requested_by,
            language_id,
            title,
            topic,
            difficulty,
            description,
            generation_model,
            fingerprint
        )
        VALUES (
            test_user,
            test_language,
            'Duplicate Question',
            'Arithmetic',
            'easy',
            'Duplicate question',
            'test-model',
            test_fingerprint
        );

        RAISE EXCEPTION 'Duplicate question accepted';

    EXCEPTION
        WHEN unique_violation THEN
            RAISE NOTICE 'PASS: Duplicate prevention';
    END;


    -- TEST 3: Question test cases and reference code.

    INSERT INTO question_test_cases (
        question_id,
        case_number,
        input_data,
        expected_output,
        is_hidden
    )
    VALUES (
        test_question, 1, '2 3', '5', FALSE
    )
    RETURNING id INTO visible_case;

    INSERT INTO question_test_cases (
        question_id,
        case_number,
        input_data,
        expected_output
    )
    VALUES (
        test_question, 2, '-5 5', '0'
    )
    RETURNING id INTO hidden_case;

    INSERT INTO question_reference_solutions (
        question_id,
        source_code,
        is_verified,
        verified_at
    )
    VALUES (
        test_question,
        'print(sum(map(int, input().split())))',
        TRUE,
        NOW()
    );

    IF NOT EXISTS (
        SELECT 1 FROM question_test_cases
        WHERE id = hidden_case AND is_hidden
    ) THEN
        RAISE EXCEPTION 'Hidden test case missing';
    END IF;

    IF NOT EXISTS (
        SELECT 1
        FROM question_reference_solutions
        WHERE question_id = test_question
            AND is_verified
    ) THEN
        RAISE EXCEPTION 'Reference solution missing';
    END IF;

    RAISE NOTICE 'PASS: Test cases and reference solution';


    -- TEST 4: Validation timestamp protection.

    BEGIN

        UPDATE questions
        SET status = 'validated'
        WHERE id = test_question;

        RAISE EXCEPTION 'Invalid validation accepted';

    EXCEPTION
        WHEN check_violation THEN
            RAISE NOTICE 'PASS: Validation protection';
    END;

    -- Simulate successful external validation.

    UPDATE questions
    SET status = 'validated',
        validated_at = NOW()
    WHERE id = test_question;


    -- TEST 5: Strict practice requires a deadline.

    BEGIN

        INSERT INTO practice_sessions (
            user_id, question_id, mode
        )
        VALUES (
            test_user, test_question, 'strict'
        );

        RAISE EXCEPTION 'Strict session without deadline';

    EXCEPTION
        WHEN check_violation THEN
            RAISE NOTICE 'PASS: Strict deadline protection';
    END;


    -- TEST 6: Strict mode prevents recorded hints.

    INSERT INTO practice_sessions (
        user_id,
        question_id,
        mode,
        expires_at
    )
    VALUES (
        test_user,
        test_question,
        'strict',
        NOW() + INTERVAL '30 minutes'
    )
    RETURNING id INTO test_session;

    BEGIN

        UPDATE practice_sessions
        SET hints_used = 1
        WHERE id = test_session;

        RAISE EXCEPTION 'Strict mode accepted hints';

    EXCEPTION
        WHEN check_violation THEN
            RAISE NOTICE 'PASS: Strict hint protection';
    END;


    -- TEST 7: Reject another user's question.

    BEGIN

        INSERT INTO practice_sessions (
            user_id,
            question_id,
            mode
        )
        VALUES (
            other_user,
            test_question,
            'guided'
        );

        RAISE EXCEPTION 'Cross-user session accepted';

    EXCEPTION
        WHEN foreign_key_violation THEN
            RAISE NOTICE 'PASS: Question ownership protection';
    END;


    -- TEST 8: Complete submission and test results.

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
        'print(sum(map(int, input().split())))'
    )
    RETURNING id INTO test_submission;

    INSERT INTO submission_test_results (
        submission_id,
        question_id,
        test_case_id,
        status,
        actual_output,
        runtime_ms
    )
    VALUES
        (
            test_submission,
            test_question,
            visible_case,
            'passed',
            '5',
            10
        ),
        (
            test_submission,
            test_question,
            hidden_case,
            'passed',
            '0',
            10
        );

    UPDATE submissions
    SET status = 'completed',
        verdict = 'accepted',
        runtime_ms = 20,
        completed_at = NOW()
    WHERE id = test_submission;

    IF NOT EXISTS (
        SELECT 1 FROM submissions
        WHERE id = test_submission
            AND verdict = 'accepted'
    ) THEN
        RAISE EXCEPTION 'Submission evaluation failed';
    END IF;

    IF (
        SELECT COUNT(*)
        FROM submission_test_results
        WHERE submission_id = test_submission
            AND status = 'passed'
    ) <> 2 THEN
        RAISE EXCEPTION 'Incorrect test results';
    END IF;

    RAISE NOTICE 'PASS: Submission workflow';


    -- TEST 9: Prevent cross-question test results.

    INSERT INTO questions (
        requested_by,
        language_id,
        title,
        topic,
        difficulty,
        description,
        generation_model,
        fingerprint
    )
    VALUES (
        test_user,
        test_language,
        'Another Question',
        'Arithmetic',
        'easy',
        'Another arithmetic question',
        'test-model',
        REPEAT('b', 64)
    )
    RETURNING id INTO other_question;

    INSERT INTO question_test_cases (
        question_id,
        case_number,
        expected_output
    )
    VALUES (
        other_question, 1, '10'
    )
    RETURNING id INTO unrelated_case;

    BEGIN

        INSERT INTO submission_test_results (
            submission_id,
            question_id,
            test_case_id,
            status
        )
        VALUES (
            test_submission,
            test_question,
            unrelated_case,
            'passed'
        );

        RAISE EXCEPTION 'Unrelated test case accepted';

    EXCEPTION
        WHEN foreign_key_violation THEN
            RAISE NOTICE 'PASS: Test case identity protection';
    END;


    -- TEST 10: Complete practice session.

    UPDATE practice_sessions
    SET status = 'submitted',
        completed_at = NOW()
    WHERE id = test_session;

    IF NOT EXISTS (
        SELECT 1 FROM practice_sessions
        WHERE id = test_session
            AND status = 'submitted'
            AND completed_at IS NOT NULL
    ) THEN
        RAISE EXCEPTION 'Session completion failed';
    END IF;

    RAISE NOTICE 'PASS: Practice session completion';

    RAISE NOTICE 'ALL 10 QUESTION SCHEMA TESTS PASSED';

END;
$$;

ROLLBACK;
