-- +goose Up
ALTER TABLE github_publish_jobs DROP CONSTRAINT github_publish_jobs_publish_type_check;
ALTER TABLE github_publish_jobs DROP CONSTRAINT publish_source_check;
ALTER TABLE github_publish_jobs ADD COLUMN review_id UUID;
ALTER TABLE github_publish_jobs ADD COLUMN publish_metadata JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(publish_metadata)='object');
ALTER TABLE github_publish_jobs ADD CONSTRAINT publish_review_owner_fk FOREIGN KEY(review_id,user_id) REFERENCES code_reviews(id,user_id) ON DELETE CASCADE;
ALTER TABLE github_publish_jobs ADD CONSTRAINT github_publish_jobs_publish_type_check CHECK(publish_type IN ('solution','progress','weekly_summary','profile_readme','review_fix'));
ALTER TABLE github_publish_jobs ADD CONSTRAINT publish_source_check CHECK ((publish_type='solution')=(submission_id IS NOT NULL) AND (publish_type='review_fix')=(review_id IS NOT NULL));
-- +goose Down
-- +goose StatementBegin
DO $$ BEGIN IF EXISTS(SELECT 1 FROM github_publish_jobs WHERE review_id IS NOT NULL OR publish_metadata<>'{}'::jsonb) THEN RAISE EXCEPTION 'F11 publishing history exists; downgrade refused'; END IF; END $$;
-- +goose StatementEnd
ALTER TABLE github_publish_jobs DROP CONSTRAINT publish_source_check;
ALTER TABLE github_publish_jobs DROP CONSTRAINT github_publish_jobs_publish_type_check;
ALTER TABLE github_publish_jobs DROP CONSTRAINT publish_review_owner_fk;
ALTER TABLE github_publish_jobs DROP COLUMN review_id, DROP COLUMN publish_metadata;
ALTER TABLE github_publish_jobs ADD CONSTRAINT github_publish_jobs_publish_type_check CHECK(publish_type IN ('solution','progress','weekly_summary','profile_readme'));
ALTER TABLE github_publish_jobs ADD CONSTRAINT publish_source_check CHECK ((publish_type='solution')=(submission_id IS NOT NULL));
