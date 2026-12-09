# Database Migrations

CodeMentor AI uses Goose to manage PostgreSQL schema
changes through version-controlled SQL migrations.

## Apply pending migrations

Run from the backend directory:

```bash
set -a
source .env
set +a

go run ./cmd/migrate up
```

## Check migration status

```bash
go run ./cmd/migrate status
```

## Migration naming convention

```text
00001_enable_pgvector.sql
00002_users_and_languages.sql
00003_questions_and_submissions.sql
```

## Rules

- Never commit database credentials.
- Never modify previously released migrations.
- Create a new migration for every schema change.
- Validate migrations locally before deployment.
- Do not delete database volumes to apply migrations.
- Run migrations through a single deployment job.
- Back up production data before destructive changes.
