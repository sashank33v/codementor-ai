# CodeMentor AI — F4 (C039–C046)

Apply against the committed F3 baseline, from the project root:

```bash
bash /path/to/extracted/complete.sh "$PWD"
```

This installs the code, generates an internal service credential, leaves new cloud inference disabled, runs regression tests, applies additive migration 8, rebuilds the AI and Go containers, and runs live local tests using a mocked provider and real PostgreSQL. No actual inference API call is made by default. No commits are automatic. Existing unrelated `.env` values and volumes are preserved.

To configure real providers and explicitly authorize a small live probe (provider charges/quota may apply), use:

```bash
bash /path/to/extracted/complete.sh "$PWD" --configure --live
```

If source files were already applied, use `resume.sh` with the same flags. Enter your own model IDs from the provider dashboard and keys at the hidden terminal prompts. Never paste them into chat or commit them. The default configuration has no keys; if configured previously, `--configure` changes only F4-specific values. Answer no to leave existing configuration unchanged when asked whether to configure. `--live` exercises the configured provider chain, not every provider independently. To test a particular provider independently configure only that provider. Real inference cannot be guaranteed free. Use free-only accounts/quotas and avoid billing-enabled keys unless you explicitly accept possible charges. The daily attempt cap is not a spending cap.

## Architecture

- `ai-service/app/llm`: provider-neutral models, versioned prompt builder, settings, three HTTP adapters, usage ledger, bounded fallback/retry service, internal routes.
- Gemini REST generateContent, Groq chat completions, optional Ollama chat (existing local instance only). Models configured by operator, no model guessing. No automatic Ollama installation or model download on resource-constrained host.
- `backend/internal/clients/ai/llm.go`: Go internal LLM client for future review/question/mentor services. `GET /api/v1/llm/status` is JWT protected. Raw generation is not publicly exposed; internal `/internal/llm/generate` requires a separate shared credential. Docker internal HTTP and host loopback only; production transport hardening required.
- `00008_llm_usage.sql`: one durable row per attempt, including retries/fallback; records reported input/output/total/reasoning/cache token counts and latency; unknown counts remain NULL. Input/context/system byte counts are not token counts. Provider-reported reasoning/cached counts may overlap other counters, never sum them as independent costs. No prompts, API keys or generated text persisted in ledger. Reserve attempts before sending; interrupted calls can remain started. Daily UTC global attempt budget (default 100) and 2 in-flight requests per process; not a token quota or monetary guarantee. Retries may incur extra charges. Maximum 3 attempts per request; per-provider timeout 18s, upstream deadline 55s (DB overhead can extend it). No fallback for explicit safety/refusal responses. Structured JSON object with `answer` validated locally, duplicate keys rejected. Output token cap 64–2048, input+context 32 KiB. Ollama context limits/model-specific truncation need verification for longer real prompts. Real task schemas and retrieval in later phases. No user-facing free-form AI endpoint yet.
- Migration 8 updates the foundation catalog expected table count to 29, preserving prior migrations. No changes to execution VM, Piston, or runtime capability flags.

## Checkpoint mapping
C039 abstraction; C040 Gemini; C041 Groq; C042 optional Ollama adapter; C043 bounded retries/fallback and capacity; C044 per-attempt usage ledger; C045 prompt version and strict JSON answer schema; C046 Go integration, regression and live smoke scripts.

## Validation
Locally tested against mocked HTTP responses; live provider keys, PostgreSQL migration, full Go 1.26 repository compilation and Docker integration must be confirmed on target. Go tests here can use a matching base-client contract but not the actual full repo. The full target script executes prior suites and records a distinct result for optional live inference. If a stage fails, fix it and rerun `resume.sh`; don't commit unvalidated changes.

Provider docs: https://ai.google.dev/api/generate-content ; https://console.groq.com/docs/api-reference ; https://docs.ollama.com/api/chat .
