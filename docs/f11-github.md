# F11 — GitHub integration

## Scope and credential handling

The backend supports repository-scoped fine-grained personal access tokens (PATs), not OAuth or GitHub App installation. Enable the feature with a separate 32-byte AES-256-GCM key via `python3 scripts/configure_f11.py`. The operator must keep a secure backup of the key, never commit it, and not replace it while encrypted credentials exist. Set the smallest permissions: Metadata (read), Contents (read), Pull requests (read) for read workflows; Contents (write) and Pull requests (write) only for an explicitly selected disposable publishing repo. Fine-grained PAT restrictions and organization approvals may limit access. No token is returned to clients, put in logs or sent to the AI service. Local disconnect clears encrypted credentials; remote PAT revocation must be performed in GitHub settings. No automatic token refresh. Transport uses only fixed HTTPS `api.github.com`, no redirect or environment proxy. Use HTTPS for deployed client-to-backend traffic. Public deployment requires further hardening and security review.

## API

Prefix `/api/v1/github`, JWT required. POST bodies use JSON. User identity comes from JWT only.

| Method | Route | Behavior |
| --- | --- | --- |
| GET | `/connection` | configuration and local connection state |
| POST | `/connection` | `{token,consent_github_access:true}`, verify `/user`, encrypt and store; same GitHub account may reconnect |
| DELETE | `/connection` | erase local credential, deactivate repositories, cancel pending jobs; retain historical activity |
| POST | `/repositories/sync` | first 100 authorized repositories sorted by update time |
| GET | `/repositories` | owned synced active repositories |
| GET | `/repositories/:id/file?path=src/main.py` | import text at current default-branch commit, max 64 KiB, extension allowlist; not automatically sent to AI |
| POST | `/repositories/:id/activity/sync` | first 30 default-branch commits by connected author and first 30 repository PRs filtered to connected author; deduplicated |
| GET | `/activity` | 90-day observed commit/PR counts and latest 100 items |
| POST | `/publish-jobs` | preview a solution or verified review fix |
| GET | `/publish-jobs` | 50 recent job summaries (no source contents) |
| GET | `/publish-jobs/:id` | exact source preview, target, state and outcome |
| POST | `/publish-jobs/:id/approve` | explicit approval and exact approval digest |
| POST | `/publish-jobs/:id/cancel` | cancel only pending job |

Create preview JSON: `{ "repository_id":"<local UUID>", "kind":"solution", "source_id":"<accepted F8 submission UUID>", "path":"codementor/example.py", "idempotency_key":"<unique UUID>" }`. For a completed review with a passing verified suggestion use `kind: review_fix` and the review UUID. Only Python, Go and JavaScript publishing; path extension must match. Files must be new and under `codementor/`. No overwrite, merge, delete or force push. Source may contain user secrets: review the entire preview, repository visibility, and path before approving. A passing supplied test is not proof of production correctness. Approval JSON: `{ "approve":true, "approval_digest":"<from preview metadata>" }`. The digest binds user/repo/source/path/base branch/base SHA/message/content. Durable database claim precedes remote changes. Creates deterministic branch `codementor/<job UUID>`, creates one file commit, then draft PR. Repeated approval does not resend writes; base changes require new preview. Maximum 5 previews/user/24 hours, two concurrent remote operations/backend process. Failure may leave branch/commit/PR upstream. Inspect manually before any new attempt; failed/ambiguous writes are not retried or automatically deleted. Stale running jobs require operator investigation. GitHub account ID is uniquely associated with one CodeMentor account; changing accounts is not supported without explicit lifecycle work.

Strict practice blocks repository, import, activity and job access; connection status/disconnect remain accessible for credential safety. A running publish operation blocks strict-session start and disconnection. Existing F6 review endpoint is used for code analysis: frontend must obtain separate external-AI consent before sending imported source there. Hidden tests/reference solutions are not included in import/export. Treat imported text and GitHub titles as untrusted UI content.

## Validation

`complete.sh` applies guarded source changes, optionally configures the encryption key (`--enable-github`), runs client unit/race tests, additive migration 14, real PostgreSQL with mock GitHub transport, and actual local HTTP/JWT checks. No external writes. `python3 scripts/verify_f11_live.py` uses a real local CodeMentor account and repository-scoped PAT. `--publish` requires a disposable repo and existing accepted submission or verified review, shows exact preview and requires typing `PUBLISH owner/repo` before creating a draft PR. Requires a nonempty repository and GitHub permissions allowing draft PRs. No automatic remote cleanup. `bash scripts/verify_f1_f11.sh --live --precommit` tests all phases; GitHub upstream is mocked there, so no repeated PRs. Complete actual upstream check separately before enabling the feature in frontend. The final report records source fingerprint and base commit. `commit.sh` requires a passing cumulative report for that source.

## Deliberate limits

No full contribution calendar or GraphQL contribution totals; observed commits and PRs are a bounded sample. No automatic portfolio README/weekly summary publication, no OAuth browser flow, no bulk import, no direct updating of existing source files. Those are extensions, not claimed delivered. Full backend build, actual database and live GitHub behavior must be validated on target host. Production-scale throughput, fault reconciliation and security hardening remain pending.
