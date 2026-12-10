# F6 — AI code review (C056–C066)

## Scope and architecture

JWT-authenticated Go API → request/strict-practice checks → bounded review reservation in PostgreSQL → language-specific static signals → F5 local hybrid retrieval → F4 `code_review` structured JSON generation (Gemini/Groq) → strict response validation → optional F3 trusted-local baseline/fix execution → atomic review/finding/suggestion/citation persistence → owner-only history.

No new external service, model download, paid dependency, or mandatory API is introduced. F4 daily provider-attempt budget remains in effect. F6 adds a rolling 24-hour maximum of five review records per user (including failed records), one active review per backend process, 10,000-byte UTF-8 source limit, at most eight AI findings, one suggested complete source file, two user-supplied cases, and five-minute request context. Migration 10 adds review metadata and an LLM request correlation ID; existing 29 tables and records remain. Do not downgrade if code-review usage exists.

### Checkpoints

| ID | Scope |
|---|---|
| C056 | Request validation, external-AI consent, bounded reservation |
| C057 | Go parser/AST signals; Python/JS conservative line-pattern signals |
| C058 | F5 language-filtered retrieval and labeled evidence |
| C059 | AI bug/security findings, bounded schema |
| C060 | AI quality and time/space complexity estimates (not benchmarks) |
| C061 | Fixed severity and category enums, source-line validation |
| C062 | Optional complete corrected code and explanation |
| C063 | Explicitly opted-in baseline/fix comparison using existing F3 runner |
| C064 | Transactional storage and exact citation identity check |
| C065 | JWT, strict-practice creation guard and owner-only detail/history |
| C066 | Unit, race, database, live provider and optional live executor tests |

## API

All routes require a current access token. Do not send passwords, API keys, proprietary code or other confidential data to a review; source is stored in PostgreSQL and sent to the configured external LLM only after explicit consent. No hidden cases or expected outputs are sent to the LLM. Test execution is opt-in, restricted to existing trusted-local F3 configuration; F6 does not turn it on.

`POST /api/v1/reviews` (application/json):

```json
{
  "language": "python",
  "source_code": "def append_item(value, items=[]):\n    items.append(value)\n    return items\n\nprint(append_item(1))\nprint(append_item(2))\n",
  "explanation_language": "english",
  "consent_external_ai": true,
  "verify_fix": true,
  "verification_cases": [{"stdin":"","expected_stdout":"[1]\n[2]\n"}]
}
```

Use `verify_fix: false` and omit cases for static/AI review without execution. English/Telgish supported. Go, Python and JavaScript only. No practice/submission ID accepted: this API reviews an explicitly supplied independent snippet/file. For active strict practice, creation is blocked with 409; history remains available. F8 must coordinate strict-session transitions and all assistance endpoints.

201 completed response includes review ID, original source, summary, score and complexity estimates, findings and line ranges, suggestions, actual verification status, citations with source metadata and exact excerpts, LLM request ID and usage metadata. `GET /api/v1/reviews?limit=20&offset=0` returns owner-only summary history. `GET /api/v1/reviews/:id` returns owner-only full record; another user's ID returns 404. Limits 1–50, offset 0–10000. Authentication required (401), bad request/consent (400), strict-practice (409), busy/budget (429), provider or storage unavailable (503), invalid model output (502). Failed accepted requests persist a failed review with a safe reason and ID when DB is reachable. Interrupted backend processes may leave `running` records; durable job recovery is deferred.

## Verification semantics

`passed` means the suggested code produced exact expected stdout and successful execution for every supplied case (including final newline); it does not establish general correctness. Baseline results are recorded separately. If baseline also passes, the supplied cases do not demonstrate a behavioral fix. `failed` means at least one completed case failed. `unavailable` is used for disabled/unavailable infrastructure or strict-practice state changes. `unverified` means not requested or no fix. No AI claim can set verification status. Actual execution follows F3's existing gateway runtime limits; review tests never run code in Go or Python application containers. No verification without user cases. The API does not automatically apply code changes.

## Limitations

Static checks are deliberately small: Go parser and AST rules, Python/JS line-pattern heuristics (can miss bugs or flag text inside strings). AI score and complexity are estimates. Security review is advisory, not a vulnerability scanner or a substitute for security testing. Citations validate retrieved IDs/content/language, not semantic entailment. No corpus hit means code-only AI findings with empty citations. Corpus initially only 12 starter chunks; broader evaluation and docs ingestion remain. Fix verification is not a hidden-test judge. A synchronous review can take minutes; durable background jobs, multi-instance global capacity coordination, stuck-review recovery, strict-mode race-free coordination and production sandbox hardening are future work. Never expose existing trusted-local executor publicly. No frontend or new language capability flags are enabled in F6.

## Validation

`complete.sh <repo> --live --verify-fix` applies the guarded patch, compiles/vets/tests Go, builds images, runs Python regression, applies migration 10, runs existing database catalog and schema checks plus F6 store tests, starts AI/backend and executes a smoke test using unique temporary accounts. --live consumes provider quota. --verify-fix additionally requires live F3 gateway and runs harmless fixture programs. Without flags, live calls/verification are skipped and clearly labeled. Cleanup deletes only generated test users (F4 usage ledger retains attempts with nullable user ownership according to its schema). Inspect live logs for actual results. `resume.sh` reruns validation without reapplying the patch.

After tests pass, run the package `commit.sh <repo>` only after reviewing the source changes. It commits explicit source paths in two stages and pushes; it refuses pre-existing staged changes, does not touch actual .env files or model artifacts. Never commit secrets.
