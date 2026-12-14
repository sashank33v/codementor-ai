# CodeMentor F13 final consolidated local batch

Run from the extracted directory: `bash run.sh "$HOME/PROJECT/codementor-ai"`.
It installs only an additive `scripts/f13_release/` toolkit (conflicting files abort), runs its unit tests, and then performs the candidate review. It does not alter the live application Dockerfiles, Compose files, `.env`, old executor, existing database/volumes, or active services. New images are retained; temporary containers/networks/anonymous volumes created by this batch are removed by exact recorded IDs and labels. All reports remain private under `~/.codementor-f13-ops/final-batch-*`.

## Scope

- Reuse the validated Backend and AI image IDs from commit `6f7d5b45b7d09277ba30f06b48aa81313871fad0` only if their application source has not changed. Reuse runtime scans and verify effective private service image pins. AI rootfs evidence has complete observed OS/Python package inventory, but original image archive scanning remains unavailable. No new scan is represented as having occurred for those images.
- Build PostgreSQL 16 Alpine from the official Postgres image and the exact extension version read from the old pgvector image. Record upstream source commit and base digest. Use a fresh disposable database; verify 14 migrations, pgvector and a logical restore of the previously verified staging backup. Never attach the old volume. libc/collation compatibility still needs production migration review.
- Build Grafana candidate excluding the unused Tempo plugin only after checking repository data-source/dashboard provisioning. The derived image is a reduced-feature candidate, not an upstream fix. Retain Prometheus/Loki and exercise them against the scratch stack.
- Attempt Alertmanager v0.35.1 rebuild from verified upstream Git commit `cc2a702d3833dcdb115465827b2820cdef8a0a38`, SHA256-verified official UI assets and x/net v0.64.0, using Go 1.27.5. This is a downstream candidate, not an official patched release; build/scan/API verification may fail. Keep official source license in source provenance; do not redistribute binaries without complying with upstream licensing.
- Build the current committed frontend once from its Dockerfile with pinned resolved base digests. `npm run check` runs in the build. Scan exact new candidate identities and exact Prometheus/Loki images. Existing successful app images are not rebuilt.
- Scratch application and actual browser: register/login, dashboard, reload, profile update, feature navigation, disabled executor fail-closed, logout, JS and CSP checks. Uses the existing Playwright Python environment or `~/.cache/codementor-ui-audit/venv`. No new browser package install. External AI, GitHub, and executor disabled for this browser run. Prior actual authenticated API-to-gVisor testing remains separate evidence. This is not a live-provider/full production E2E.
- Monitoring scratch tests: Grafana health, dashboard and datasource provisioning, actual Prometheus backend scrape, Grafana Prometheus/Loki queries, local synthetic Alertmanager API alert. No real notifications or credentials. Old monitoring/DB candidates may be used explicitly for local fallback if builds fail; fallback does not satisfy release clearance.

## Resume

If an independent stage fails, inspect `summary.json` and the specific private `.build.log`, `.scan.log`, `browser.log`, or `monitor-smoke.log`. The runner continues where feasible and reports each stage. Run `bash run.sh "$HOME/PROJECT/codementor-ai" --resume "$HOME/.codementor-f13-ops/final-batch-<actual timestamp>"` to reuse identity-verified zero-finding candidate scans from that report on the same source commit. It will repeat disposable functional checks, not successful image builds/scans. Do not paste private environment files or logs containing credentials.

## Public release is intentionally not automatic

`local_regression=PASS` and `candidate_scan_gate=PASS_WITH_DOCUMENTED_ROOTFS_LIMITATION` mean local candidate evidence, not a public-release approval. `public_release=BLOCKED` is unconditional in this local batch. A production release still requires selection of hosting, private executor connectivity, secret storage, registry publishing by immutable digest, a trusted TLS/DNS edge, a reviewed logical database migration and rollback, full image scan coverage or explicit documented security review, live AI/RAG/GitHub validation, current CI confirmation, and operator approval. No hosting details/production credentials were supplied. The batch does not force changes or waive vulnerabilities.

## Git

After reviewing the source and results: `git add -- scripts/f13_release/ && git diff --cached --check && git diff --cached --stat`. Only commit/push this additive tooling after reviewing its tests; do not commit reports, secrets, or database dumps.
