-- +goose Up

-- ==========================================
-- 1. EMBEDDING MODEL REGISTRY
-- ==========================================

CREATE TABLE embedding_models (
    id INTEGER GENERATED ALWAYS AS IDENTITY PRIMARY KEY,

    provider VARCHAR(100) NOT NULL,

    model_name VARCHAR(200) NOT NULL,

    model_revision VARCHAR(150) NOT NULL,

    dimensions INTEGER NOT NULL DEFAULT 384
        CHECK (dimensions = 384),

    is_active BOOLEAN NOT NULL DEFAULT FALSE,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (provider, model_name, model_revision)
);


-- ==========================================
-- 2. KNOWLEDGE SOURCES
-- ==========================================

CREATE TABLE knowledge_sources (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    language_id INTEGER NOT NULL
        REFERENCES programming_languages(id),

    name VARCHAR(200) NOT NULL,

    base_url TEXT NOT NULL,

    source_type VARCHAR(30) NOT NULL
        DEFAULT 'official_documentation'
        CHECK (source_type IN (
            'official_documentation',
            'official_tutorial',
            'licensed_reference'
        )),

    license_name VARCHAR(150),

    license_url TEXT,

    ingestion_allowed BOOLEAN NOT NULL DEFAULT FALSE,

    is_active BOOLEAN NOT NULL DEFAULT TRUE,

    last_synced_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT source_url_check
        CHECK (base_url ~ '^https://'),

    CONSTRAINT source_license_check
        CHECK (
            NOT ingestion_allowed OR
            (
                license_name IS NOT NULL AND
                LENGTH(TRIM(license_name)) > 0 AND
                license_url IS NOT NULL
            )
        ),

    UNIQUE (language_id, base_url)
);

CREATE INDEX knowledge_sources_language_idx
    ON knowledge_sources(language_id);


-- ==========================================
-- 3. KNOWLEDGE DOCUMENTS
-- ==========================================

CREATE TABLE knowledge_documents (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    source_id UUID NOT NULL
        REFERENCES knowledge_sources(id)
        ON DELETE CASCADE,

    title VARCHAR(500) NOT NULL,

    document_url TEXT NOT NULL
        CHECK (document_url ~ '^https://'),

    document_version VARCHAR(150),

    content TEXT NOT NULL
        CHECK (LENGTH(TRIM(content)) > 0),

    content_hash VARCHAR(64) NOT NULL
        CHECK (content_hash ~ '^[0-9a-f]{64}$'),

    metadata JSONB NOT NULL DEFAULT '{}'
        CHECK (jsonb_typeof(metadata) = 'object'),

    is_active BOOLEAN NOT NULL DEFAULT TRUE,

    fetched_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    UNIQUE (source_id, document_url, content_hash)
);

CREATE INDEX knowledge_documents_source_idx
    ON knowledge_documents(source_id);

CREATE INDEX knowledge_documents_url_idx
    ON knowledge_documents(document_url);


-- ==========================================
-- 4. KNOWLEDGE CHUNKS AND EMBEDDINGS
-- ==========================================

CREATE TABLE knowledge_chunks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    document_id UUID NOT NULL
        REFERENCES knowledge_documents(id)
        ON DELETE CASCADE,

    embedding_model_id INTEGER NOT NULL
        REFERENCES embedding_models(id),

    chunk_index INTEGER NOT NULL
        CHECK (chunk_index >= 0),

    heading TEXT,

    anchor_url TEXT
        CHECK (
            anchor_url IS NULL OR
            anchor_url ~ '^https://'
        ),

    content TEXT NOT NULL
        CHECK (LENGTH(TRIM(content)) > 0),

    content_hash VARCHAR(64) NOT NULL
        CHECK (content_hash ~ '^[0-9a-f]{64}$'),

    token_count INTEGER NOT NULL
        CHECK (token_count > 0),

    embedding VECTOR(384) NOT NULL,

    metadata JSONB NOT NULL DEFAULT '{}'
        CHECK (jsonb_typeof(metadata) = 'object'),

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT chunk_nonzero_embedding_check
        CHECK ((embedding <#> embedding) < 0),

    UNIQUE (
        document_id,
        embedding_model_id,
        chunk_index
    )
);

CREATE INDEX knowledge_chunks_document_idx
    ON knowledge_chunks(document_id);

CREATE INDEX knowledge_chunks_model_idx
    ON knowledge_chunks(embedding_model_id);


-- HNSW index for cosine distance search.

CREATE INDEX knowledge_chunks_embedding_hnsw_idx
    ON knowledge_chunks
    USING hnsw (embedding vector_cosine_ops)
    WITH (
        m = 16,
        ef_construction = 64
    );


-- ==========================================
-- 5. RAG CITATIONS FOR AI REVIEWS
-- ==========================================

CREATE TABLE review_citations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    review_id UUID NOT NULL
        REFERENCES code_reviews(id)
        ON DELETE CASCADE,

    finding_id UUID,

    chunk_id UUID NOT NULL
        REFERENCES knowledge_chunks(id)
        ON DELETE RESTRICT,

    similarity_score DOUBLE PRECISION NOT NULL
        CHECK (
            similarity_score BETWEEN -1 AND 1
        ),

    retrieval_rank INTEGER NOT NULL
        CHECK (retrieval_rank > 0),

    quoted_excerpt TEXT,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT citation_finding_identity_fk
        FOREIGN KEY (finding_id, review_id)
        REFERENCES review_findings(id, review_id)
        ON DELETE CASCADE,

    UNIQUE NULLS NOT DISTINCT (
        review_id,
        finding_id,
        chunk_id
    )
);

CREATE INDEX review_citations_review_idx
    ON review_citations(review_id);

CREATE INDEX review_citations_finding_idx
    ON review_citations(finding_id);

CREATE INDEX review_citations_chunk_idx
    ON review_citations(chunk_id);
