\set ON_ERROR_STOP on

BEGIN;

DO $$
DECLARE
    test_user UUID;
    test_language INTEGER;
    test_model INTEGER;
    test_source UUID;
    test_document UUID;

    relevant_chunk UUID;
    unrelated_chunk UUID;
    retrieved_chunk UUID;

    test_review UUID;
    other_review UUID;
    test_finding UUID;

    query_vector VECTOR(384);
    unrelated_vector VECTOR(384);

    similarity DOUBLE PRECISION;

BEGIN

    -- Temporary test user and language.

    INSERT INTO users (display_name)
    VALUES ('RAG Schema Test User')
    RETURNING id INTO test_user;

    SELECT id INTO STRICT test_language
    FROM programming_languages
    WHERE slug = 'go';


    -- TEST 1: Embedding model registration.

    INSERT INTO embedding_models (
        provider,
        model_name,
        model_revision,
        dimensions
    )
    VALUES (
        'test-provider',
        'test-embedding-model',
        gen_random_uuid()::TEXT,
        384
    )
    RETURNING id INTO test_model;

    RAISE NOTICE
        'PASS: Embedding model registration';


    -- TEST 2: Source and document storage.

    INSERT INTO knowledge_sources (
        language_id,
        name,
        base_url
    )
    VALUES (
        test_language,
        'Synthetic Go Documentation',
        'https://example.invalid/' ||
            gen_random_uuid()::TEXT
    )
    RETURNING id INTO test_source;

    INSERT INTO knowledge_documents (
        source_id,
        title,
        document_url,
        content,
        content_hash
    )
    VALUES (
        test_source,
        'Go Synchronization',
        'https://example.invalid/go/sync',
        'Synthetic documentation about synchronization.',
        REPEAT('a', 64)
    )
    RETURNING id INTO test_document;

    RAISE NOTICE
        'PASS: Source and document storage';


    -- TEST 3: Ingestion license protection.

    BEGIN

        UPDATE knowledge_sources
        SET ingestion_allowed = TRUE
        WHERE id = test_source;

        RAISE EXCEPTION
            'Unlicensed ingestion accepted';

    EXCEPTION
        WHEN check_violation THEN

            RAISE NOTICE
                'PASS: Ingestion license metadata protection';

    END;


    -- TEST 4: Duplicate document prevention.

    BEGIN

        INSERT INTO knowledge_documents (
            source_id,
            title,
            document_url,
            content,
            content_hash
        )
        VALUES (
            test_source,
            'Duplicate Document',
            'https://example.invalid/go/sync',
            'Duplicate content',
            REPEAT('a', 64)
        );

        RAISE EXCEPTION
            'Duplicate document accepted';

    EXCEPTION
        WHEN unique_violation THEN

            RAISE NOTICE
                'PASS: Duplicate document prevention';

    END;


    -- Generate synthetic 384-dimensional vectors.
    -- A = [1, 0, 0, ..., 0]
    -- B = [0, 1, 0, ..., 0]

    query_vector := (
        ARRAY[1.0::REAL] ||
        array_fill(0.0::REAL, ARRAY[383])
    )::VECTOR;

    unrelated_vector := (
        ARRAY[0.0::REAL, 1.0::REAL] ||
        array_fill(0.0::REAL, ARRAY[382])
    )::VECTOR;


    -- TEST 5: Chunk and embedding storage.

    INSERT INTO knowledge_chunks (
        document_id,
        embedding_model_id,
        chunk_index,
        heading,
        content,
        content_hash,
        token_count,
        embedding
    )
    VALUES (
        test_document,
        test_model,
        0,
        'Mutex',
        'Mutex protects shared state.',
        REPEAT('b', 64),
        10,
        query_vector
    )
    RETURNING id INTO relevant_chunk;

    INSERT INTO knowledge_chunks (
        document_id,
        embedding_model_id,
        chunk_index,
        heading,
        content,
        content_hash,
        token_count,
        embedding
    )
    VALUES (
        test_document,
        test_model,
        1,
        'Slices',
        'Slices contain a sequence of elements.',
        REPEAT('c', 64),
        10,
        unrelated_vector
    )
    RETURNING id INTO unrelated_chunk;

    RAISE NOTICE
        'PASS: Chunk and embedding storage';


    -- TEST 6: Incorrect vector dimensions rejected.

    BEGIN

        UPDATE knowledge_chunks
        SET embedding = '[1,2,3]'::VECTOR
        WHERE id = relevant_chunk;

        RAISE EXCEPTION
            'Incorrect vector dimension accepted';

    EXCEPTION
        WHEN data_exception THEN

            RAISE NOTICE
                'PASS: Vector dimension protection';

    END;


    -- TEST 7: Zero vector rejected.

    BEGIN

        UPDATE knowledge_chunks
        SET embedding = (
            array_fill(0.0::REAL, ARRAY[384])
        )::VECTOR
        WHERE id = relevant_chunk;

        RAISE EXCEPTION
            'Zero embedding accepted';

    EXCEPTION
        WHEN check_violation THEN

            RAISE NOTICE
                'PASS: Zero embedding protection';

    END;


    -- TEST 8: Duplicate chunk position rejected.

    BEGIN

        INSERT INTO knowledge_chunks (
            document_id,
            embedding_model_id,
            chunk_index,
            content,
            content_hash,
            token_count,
            embedding
        )
        VALUES (
            test_document,
            test_model,
            0,
            'Duplicate chunk position',
            REPEAT('d', 64),
            10,
            query_vector
        );

        RAISE EXCEPTION
            'Duplicate chunk accepted';

    EXCEPTION
        WHEN unique_violation THEN

            RAISE NOTICE
                'PASS: Duplicate chunk prevention';

    END;


    -- TEST 9: Cosine similarity retrieval.

    SELECT
        id,
        1 - (embedding <=> query_vector)
    INTO STRICT
        retrieved_chunk,
        similarity
    FROM knowledge_chunks
    WHERE document_id = test_document
        AND embedding_model_id = test_model
    ORDER BY embedding <=> query_vector
    LIMIT 1;

    IF retrieved_chunk IS DISTINCT FROM relevant_chunk THEN

        RAISE EXCEPTION
            'Incorrect chunk retrieved';

    END IF;

    IF ABS(similarity - 1.0) > 0.000001 THEN

        RAISE EXCEPTION
            'Unexpected similarity: %',
            similarity;

    END IF;

    RAISE NOTICE
        'PASS: Cosine similarity retrieval';


    -- Create temporary review context.

    INSERT INTO code_reviews (
        user_id,
        language_id,
        source_code
    )
    VALUES (
        test_user,
        test_language,
        'counter++'
    )
    RETURNING id INTO test_review;

    INSERT INTO code_reviews (
        user_id,
        language_id,
        source_code
    )
    VALUES (
        test_user,
        test_language,
        'fmt.Println("Hello")'
    )
    RETURNING id INTO other_review;

    INSERT INTO review_findings (
        review_id,
        category,
        severity,
        title,
        description
    )
    VALUES (
        test_review,
        'bug',
        'high',
        'Potential race condition',
        'Shared counter requires synchronization'
    )
    RETURNING id INTO test_finding;


    -- TEST 10: RAG citation storage.

    INSERT INTO review_citations (
        review_id,
        finding_id,
        chunk_id,
        similarity_score,
        retrieval_rank,
        quoted_excerpt
    )
    VALUES (
        test_review,
        test_finding,
        relevant_chunk,
        similarity,
        1,
        'Mutex protects shared state.'
    );

    IF NOT EXISTS (
        SELECT 1
        FROM review_citations
        WHERE review_id = test_review
            AND finding_id = test_finding
            AND chunk_id = relevant_chunk
    ) THEN

        RAISE EXCEPTION
            'Citation storage failed';

    END IF;

    RAISE NOTICE
        'PASS: RAG citation storage';


    -- TEST 11: Cross-review citation protection.

    BEGIN

        INSERT INTO review_citations (
            review_id,
            finding_id,
            chunk_id,
            similarity_score,
            retrieval_rank
        )
        VALUES (
            other_review,
            test_finding,
            relevant_chunk,
            0.9,
            1
        );

        RAISE EXCEPTION
            'Cross-review citation accepted';

    EXCEPTION
        WHEN foreign_key_violation THEN

            RAISE NOTICE
                'PASS: Citation identity protection';

    END;


    -- TEST 12: Preserve cited knowledge chunks.

    BEGIN

        DELETE FROM knowledge_chunks
        WHERE id = relevant_chunk;

        RAISE EXCEPTION
            'Cited knowledge chunk deleted';

    EXCEPTION
        WHEN foreign_key_violation THEN

            RAISE NOTICE
                'PASS: Citation history protection';

    END;


    RAISE NOTICE
        'ALL 12 RAG SCHEMA TESTS PASSED';

END;
$$;

ROLLBACK;
