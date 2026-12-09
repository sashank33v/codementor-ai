# CodeMentor AI — Database Architecture

## Technology Stack

- PostgreSQL 16
- pgvector
- pgx v5 connection pooling
- Goose SQL migrations
- HNSW cosine distance indexing
- UUID-based entity identifiers

## Local Development

Database: codementor_ai
Host: 127.0.0.1
Port: 5434

Credentials are maintained in ignored environment files.
Never commit actual database credentials.

## Migration History

| Version | Responsibility |
|---------|----------------|
| 1 | pgvector extension |
| 2 | Users and programming languages |
| 3 | Questions and submissions |
| 4 | Reviews and learning progress |
| 5 | RAG knowledge base |
| 6 | GitHub integration |

## Database Domains

### User Management

- users
- programming_languages
- language_capabilities
- user_preferences

### Coding Practice

- questions
- question_test_cases
- question_reference_solutions
- practice_sessions
- submissions
- submission_test_results

### AI Review and Learning

- code_reviews
- review_findings
- review_suggestions
- learning_progress
- mistake_notebook
- mentor_messages

### RAG Knowledge Base

- embedding_models
- knowledge_sources
- knowledge_documents
- knowledge_chunks
- review_citations

### GitHub Integration

- github_connections
- github_repositories
- github_activity
- github_publish_jobs

### Migration Management

- goose_db_version

## Database Summary

- Application tables: 25
- Migration tracking tables: 1
- Total tables: 26
- Registered programming languages: 15
- Initial embedding dimensions: 384

## Security Design

- Password hashes instead of plaintext passwords.
- Encrypted OAuth credential storage fields.
- Composite foreign keys for ownership integrity.
- Explicit approval records for publishing.
- Hidden test cases restricted to backend services.
- Parameterized queries in application repositories.
- Execution capabilities disabled until verified.

Application-level authorization, encryption, secure
execution and publishing enforcement are implemented
in their respective feature phases.

## Database Validation

Run from the project root:

```bash
./scripts/verify_database.sh
```

The script creates a temporary database, applies all
migrations, validates the schema, runs feature tests,
checks migration idempotency and removes the temporary
database.

Backend regression tests run against the existing
local development database.

The original application database is preserved.

## Migration Rules

- Never modify previously released migrations.
- Create a new migration for every schema change.
- Validate fresh database reproducibility.
- Run production migrations through a single job.
- Back up production data before destructive changes.
- Never delete volumes to resolve migration failures.
