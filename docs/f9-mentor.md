# F9 — Contextual AI mentor and debugging

The mentor reuses F4 provider routing and usage ledger, F5 retrieval, F6 review summaries, and F8 practice sessions. No additional service or model download. AI calls are explicit-consent only. Initial languages: Python, Go, JavaScript. English and Telgish prompts. API requests and answers are bounded. The history is the last two completed turns (four messages, up to 1000 bytes each), not a full-memory or summarization system. Supplied source is transient and not included in stored user message unless the user includes it in the message itself. The actual message and answer are stored. Never submit credentials or proprietary code without permission.

## API
All three endpoints require JWT; current strict practice blocks all mentor reads and writes.

- `POST /api/v1/mentor/messages`: `language`, `kind` (`explain`, `debug`, `hint`), `message`, `consent_external_ai: true`; optional `source_code`, `explanation_language` (`english`, `telgish`), `conversation_id`. A debug turn can use an owned completed `review_id`; a hint must use an owned active guided `session_id`. The server assigns hint levels and rejects a fourth hint. Context/language/kind/locale are immutable within a conversation. Omit conversation_id for a new one. Explicitly resupply current source when needed. Answers return `turn_id`, `conversation_id`, `answer`, `hint_level` (0 outside hints), `status`, `metadata`.
- `GET /api/v1/mentor/conversations`: latest 50 completed conversations, owner scoped.
- `GET /api/v1/mentor/conversations/:id`: latest 50 completed turns in chronological order, each with its paired messages. A nonexistent or foreign ID returns 404.

Debugging explains likely causes and proposed fixes, not executed/verified code. To verify a suggested correction, use F6 `/api/v1/reviews` with explicit consent, `verify_fix: true`, and user-provided verification cases. F9 does not fabricate execution status or call a local shell.

## Validation and safety boundaries
- Request body 32 KiB; message 2000 bytes, source 6000 bytes, response 6000 bytes; F4 total input budget 32 KiB and max output 1024 tokens.
- One active turn per user, 12 attempts in 24 hours (including failed attempts), one active turn per backend process. The F4 attempt budget still applies.
- Mentor reservation and strict-session startup use the existing F6/F8 owner advisory lock. In-flight turn blocks strict start. Stale started turns are recovered as failed after 3 minutes when the owner next requests a turn. Request timeout 110 seconds. This is synchronous local development, not a durable job queue.
- Hint level increases only after successful atomic turn persistence. Active guided session and current counter are rechecked before the write. A failed turn does not consume a hint.
- The prompt includes only public problem description, optional owned completed review summary, supplied user source and bounded history, plus up to three RAG excerpts. No retrieval of hidden test data or reference code. Explanations and debug responses may contain code; hint prompts disallow complete solutions and the parser rejects fenced code. A language model can still leak algorithmic details in prose; this is not proof of no solution leakage. Strict mode blocks the mentor completely, but cannot prevent outside tools.
- Citation labels must correspond to actual retrieved chunks; persistence rechecks chunk identity and source permission, and stores an excerpt snapshot. Identity checks do not prove semantic entailment; no-evidence responses may be general knowledge, not grounded answers.
- `mentor_turns` records attempts and provider metadata; `mentor_messages` stores atomic completed user/assistant pairs; migration 13 updates the existing LLM task check. Failed model responses never appear in completed conversation history.

## Testing
`complete.sh <repo> --live` applies conflict-checked additive changes, builds and runs F9 independent unit/race, selected prompt compatibility and F9 DB tests, migration 13, and real F9 API checks. `resume.sh <repo> --live` reruns after a fix without reapplying files. The live smoke uses a deterministic practice fixture and actual configured providers; no reference code is passed to the LLM. This tests behavior, not comprehensive AI answer quality or hint quality. No additional mandatory paid services; quota is consumed by live tests.

F1–F8 historical regression script expects migration 12 and is left unchanged; do not use it after F9. F9, F10, F11 each receive independent validation. Build a version-aware F1–F11 cumulative script after F11 and require combined PASS before premium F12 frontend. Do not commit before successful F9 requested validation.
