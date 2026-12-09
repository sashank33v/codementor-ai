-- +goose Up

-- ==========================================
-- 1. USERS
-- ==========================================

CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    email VARCHAR(254),

    display_name VARCHAR(100) NOT NULL,

    password_hash TEXT,

    email_verified_at TIMESTAMPTZ,

    is_active BOOLEAN NOT NULL DEFAULT TRUE,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT users_display_name_check
        CHECK (LENGTH(TRIM(display_name)) > 0),

    CONSTRAINT users_email_check
        CHECK (
            email IS NULL OR
            (LENGTH(email) > 0 AND email = TRIM(email))
        ),

    CONSTRAINT users_password_email_check
        CHECK (password_hash IS NULL OR email IS NOT NULL)
);

-- Case-insensitive email uniqueness.

CREATE UNIQUE INDEX users_email_unique_idx
    ON users (LOWER(email))
    WHERE email IS NOT NULL;


-- ==========================================
-- 2. PROGRAMMING LANGUAGES
-- ==========================================

CREATE TABLE programming_languages (
    id INTEGER GENERATED ALWAYS AS IDENTITY PRIMARY KEY,

    slug VARCHAR(50) NOT NULL UNIQUE,

    name VARCHAR(100) NOT NULL,

    monaco_language VARCHAR(50) NOT NULL,

    is_active BOOLEAN NOT NULL DEFAULT TRUE,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT languages_slug_check
        CHECK (slug ~ '^[a-z][a-z0-9-]*$')
);


-- ==========================================
-- 3. LANGUAGE CAPABILITIES
-- ==========================================

CREATE TABLE language_capabilities (
    language_id INTEGER PRIMARY KEY
        REFERENCES programming_languages(id)
        ON DELETE CASCADE,

    review_enabled BOOLEAN NOT NULL DEFAULT FALSE,

    generation_enabled BOOLEAN NOT NULL DEFAULT FALSE,

    execution_enabled BOOLEAN NOT NULL DEFAULT FALSE,

    testing_enabled BOOLEAN NOT NULL DEFAULT FALSE,

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT capabilities_testing_check
        CHECK (NOT testing_enabled OR execution_enabled)
);


-- ==========================================
-- 4. USER PREFERENCES
-- ==========================================

CREATE TABLE user_preferences (
    user_id UUID PRIMARY KEY
        REFERENCES users(id)
        ON DELETE CASCADE,

    preferred_language_id INTEGER
        REFERENCES programming_languages(id)
        ON DELETE SET NULL,

    explanation_language VARCHAR(20)
        NOT NULL DEFAULT 'english',

    preferred_difficulty VARCHAR(20)
        NOT NULL DEFAULT 'easy',

    preferred_practice_mode VARCHAR(20)
        NOT NULL DEFAULT 'guided',

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT preferences_explanation_check
        CHECK (
            explanation_language IN (
                'english', 'telgish'
            )
        ),

    CONSTRAINT preferences_difficulty_check
        CHECK (
            preferred_difficulty IN (
                'easy', 'medium', 'hard'
            )
        ),

    CONSTRAINT preferences_practice_mode_check
        CHECK (
            preferred_practice_mode IN (
                'guided', 'strict'
            )
        )
);

CREATE INDEX preferences_language_idx
    ON user_preferences(preferred_language_id);


-- ==========================================
-- 5. SEED PROGRAMMING LANGUAGES
-- ==========================================

INSERT INTO programming_languages
    (slug, name, monaco_language)
VALUES
    ('python',     'Python',     'python'),
    ('go',         'Go',         'go'),
    ('javascript', 'JavaScript', 'javascript'),
    ('typescript', 'TypeScript', 'typescript'),
    ('java',       'Java',       'java'),
    ('c',          'C',          'c'),
    ('cpp',        'C++',        'cpp'),
    ('csharp',     'C#',         'csharp'),
    ('rust',       'Rust',       'rust'),
    ('php',        'PHP',        'php'),
    ('ruby',       'Ruby',       'ruby'),
    ('kotlin',     'Kotlin',     'kotlin'),
    ('swift',      'Swift',      'swift'),
    ('sql',        'SQL',        'sql'),
    ('bash',       'Bash',       'shell');


-- ==========================================
-- 6. INITIALIZE LANGUAGE CAPABILITIES
-- ==========================================

INSERT INTO language_capabilities (language_id)
SELECT id
FROM programming_languages;
