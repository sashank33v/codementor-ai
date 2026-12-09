\set ON_ERROR_STOP on

BEGIN;

DO $$
DECLARE
    test_user_id UUID;
    test_language_id INTEGER;
    test_email TEXT;
    language_count INTEGER;
    capability_count INTEGER;
BEGIN

    -- TEST 1: All languages seeded.

    SELECT COUNT(*)
    INTO language_count
    FROM programming_languages;

    IF language_count <> 15 THEN
        RAISE EXCEPTION
            'Expected 15 languages, got %',
            language_count;
    END IF;

    RAISE NOTICE 'PASS: All 15 languages seeded';


    -- TEST 2: All capabilities initialized.

    SELECT COUNT(*)
    INTO capability_count
    FROM programming_languages l
    JOIN language_capabilities c
        ON c.language_id = l.id;

    IF capability_count <> language_count THEN
        RAISE EXCEPTION
            'Language capabilities missing';
    END IF;

    RAISE NOTICE 'PASS: Language capabilities initialized';


    -- TEST 3: Create a temporary test user.

    test_email :=
        gen_random_uuid()::TEXT || '@example.invalid';

    INSERT INTO users (email, display_name)
    VALUES (test_email, 'Schema Test User')
    RETURNING id INTO test_user_id;

    IF test_user_id IS NULL THEN
        RAISE EXCEPTION 'UUID generation failed';
    END IF;

    RAISE NOTICE 'PASS: User creation and UUID generation';


    -- TEST 4: Case-insensitive email uniqueness.

    BEGIN

        INSERT INTO users (email, display_name)
        VALUES (UPPER(test_email), 'Duplicate User');

        RAISE EXCEPTION
            'Duplicate email incorrectly accepted';

    EXCEPTION
        WHEN unique_violation THEN
            RAISE NOTICE 'PASS: Duplicate email rejected';
    END;


    -- TEST 5: Default user preferences.

    INSERT INTO user_preferences (user_id)
    VALUES (test_user_id);

    IF NOT EXISTS (
        SELECT 1
        FROM user_preferences
        WHERE user_id = test_user_id
            AND explanation_language = 'english'
            AND preferred_difficulty = 'easy'
            AND preferred_practice_mode = 'guided'
    ) THEN
        RAISE EXCEPTION 'Incorrect preference defaults';
    END IF;

    RAISE NOTICE 'PASS: Default preferences';


    -- TEST 6: Invalid difficulty rejected.

    BEGIN

        UPDATE user_preferences
        SET preferred_difficulty = 'invalid'
        WHERE user_id = test_user_id;

        RAISE EXCEPTION
            'Invalid difficulty incorrectly accepted';

    EXCEPTION
        WHEN check_violation THEN
            RAISE NOTICE 'PASS: Invalid difficulty rejected';
    END;


    -- TEST 7: Invalid foreign key rejected.

    BEGIN

        INSERT INTO user_preferences (user_id)
        VALUES (gen_random_uuid());

        RAISE EXCEPTION
            'Invalid user reference incorrectly accepted';

    EXCEPTION
        WHEN foreign_key_violation THEN
            RAISE NOTICE 'PASS: Foreign key protection';
    END;


    -- TEST 8: Select preferred programming language.

    SELECT id
    INTO test_language_id
    FROM programming_languages
    WHERE slug = 'python';

    IF test_language_id IS NULL THEN
        RAISE EXCEPTION 'Python language missing';
    END IF;

    UPDATE user_preferences
    SET preferred_language_id = test_language_id
    WHERE user_id = test_user_id;

    IF NOT EXISTS (
        SELECT 1
        FROM user_preferences
        WHERE user_id = test_user_id
            AND preferred_language_id = test_language_id
    ) THEN
        RAISE EXCEPTION 'Language preference update failed';
    END IF;

    RAISE NOTICE 'PASS: Preferred language configuration';


    -- TEST 9: Testing requires execution capability.

    BEGIN

        UPDATE language_capabilities
        SET execution_enabled = FALSE,
            testing_enabled = TRUE
        WHERE language_id = test_language_id;

        RAISE EXCEPTION
            'Invalid language capabilities accepted';

    EXCEPTION
        WHEN check_violation THEN
            RAISE NOTICE 'PASS: Execution capability protection';
    END;


    -- TEST 10: Cascade deletion of user preferences.

    DELETE FROM users
    WHERE id = test_user_id;

    IF EXISTS (
        SELECT 1
        FROM user_preferences
        WHERE user_id = test_user_id
    ) THEN
        RAISE EXCEPTION 'Cascade deletion failed';
    END IF;

    RAISE NOTICE 'PASS: Cascade deletion';

    RAISE NOTICE 'ALL 10 SCHEMA TESTS PASSED';

END;
$$;

ROLLBACK;
