# F13 release foundation: local staging and CI

Baseline: F12 accepted at a563258a1c2525e21e3547dcc6f1316cb25de9a3. This is a local production-style rehearsal, **not a public deployment**.

## Architecture and boundaries

Browser → loopback 127.0.0.1:8186 → Nginx static frontend / same-origin `/api/v1/*` → Go API → PostgreSQL and FastAPI. Database, Go and AI services are on an internal Compose network; only the edge has a host port. Fresh staging volume and fresh random secrets, never existing `.env` files. No external provider or GitHub credentials. The untrusted executor is deliberately disabled. Thus the staging site can validate login, storage, routes and safety boundaries, but cannot generate questions, run code or publish to GitHub. The existing development stack remains the full local demo.

## Local run

From the repository root, run `python3 scripts/f13_staging.py`. It requires the local Docker daemon socket and Compose v2, sufficient disk/RAM, and internet for first image/dependency build. It builds images, starts isolated services, applies migrations, verifies edge headers and API behavior, creates a synthetic account, rotates and revokes its session, runs 100 bounded health requests with concurrency 8, creates a private PostgreSQL dump, restores it into a fresh temporary database in the staging instance and compares selected counts/migration/extension. No real user data is copied. The temporary restore database is dropped, but the staging test account and backup remain.

Open http://127.0.0.1:8186. Create a staging-only account for manual browser acceptance. `python3 scripts/f13_staging.py --test-only` repeats checks without rebuilding, creates another synthetic account. `python3 scripts/f13_staging.py --stop` stops/removes only the isolated containers, retains volume. Do not use `down -v`. Do not publish this HTTP port or tunnel it publicly.

Staging credential file is `~/.codementor-f13/staging.env` (0600). Reports and dumps under the same private directory; never commit/share raw dumps, secrets or logs. View only service status with `docker compose -p codementor-f13-staging --env-file "$HOME/.codementor-f13/staging.env" -f infrastructure/f13/compose.yaml ps`. Avoid `docker compose config` in shared logs: it renders secrets.

## CI

`.github/workflows/f13-ci.yml` runs on main pushes, PRs targeting main and manual dispatch. It uses hosted runners with read-only token and full-SHA-pinned first-party actions (verified v6 ref snapshots). Frontend executes lockfile install and tests/typecheck/build. Backend/AI job applies migrations to ephemeral pgvector, runs Go race tests and Python tests with DB configured, then gateway unit tests against a mock upstream. Model-dependent tests may skip when the model is absent. No live provider calls, no privileged executor, no GitHub writes and no real application secrets. Image tags are not digest-pinned yet. CI minutes and registry access depend on account and provider availability; check budget before enabling. No automatic CD or public release is configured.

## Known blockers before public exposure

- Dedicated isolation boundary for untrusted code, updated supported language runtimes, explicit resource/process/network/escape tests. Never expose Piston directly. Keep execution disabled until independently validated. Existing production env flag is not itself a safety guard.
- TLS/domain, reverse-proxy trust allowlist, client IP rate limiting, abuse controls, signup quotas, provider-wide spend limits, data retention. Current Gin trusted proxies are nil, so shared reverse-proxy IP makes auth limits global behind the proxy.
- Database least-privilege runtime role (current single staging role has migration privileges), encrypted off-host backups and timed disaster recovery; database SSL depends on host/network placement.
- Replace sessionStorage refresh token design or validate coordinated duplicated-tab rotation; verify CSP and Monaco under real browsers; protect XSS/CSRF as appropriate to final auth design. CSP allows inline styles for Monaco; script policy remains self-only.
- Structured sensitive-data-safe application logs, metrics and alerts, realistic multi-route load tests, dependency and image vulnerability scans, pinned image digests, security updates, cross-browser tests. Local health-only latency is not a production load claim.
- Hosting selection and cost verification. Existing free local resources can run this staging stack; they are not a reliable public execution host. Free cloud plans cannot be assumed to support pgvector, ONNX memory and a secure executor together. Do not enable public AI/provider usage before quotas and privacy review.

## Release gates

1. Run isolated staging test and inspect its report. Confirm current development service/volume unaffected. Check browser login, dashboards and CSP with a staging-only account.
2. Commit only new F13 foundation files. Push; inspect actual GitHub Actions jobs and skipped tests. Resolve failures.
3. Complete production-specific security, observability, load, dependency and backup gates; decide hosting/TLS and execution-disabled or fully isolated deployment scope.
4. Deploy only after explicit target approval. Verify migration/backups, health, security and rollback procedure. Do not call F13 complete based on this foundation alone.
