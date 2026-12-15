# CodeMentor AI

**An AI-powered coding mentor, code review, and hands-on developer learning platform.**

[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Python](https://img.shields.io/badge/Python-3.12-3776AB?logo=python&logoColor=white)](https://www.python.org/)
[![React](https://img.shields.io/badge/React-19-149ECA?logo=react&logoColor=white)](https://react.dev/)
[![TypeScript](https://img.shields.io/badge/TypeScript-5.9-3178C6?logo=typescript&logoColor=white)](https://www.typescriptlang.org/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-16-4169E1?logo=postgresql&logoColor=white)](https://www.postgresql.org/)
[![FastAPI](https://img.shields.io/badge/FastAPI-AI_Service-009688?logo=fastapi&logoColor=white)](https://fastapi.tiangolo.com/)
[![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?logo=docker&logoColor=white)](https://www.docker.com/)
[![CI](https://github.com/sashank33v/codementor-ai/actions/workflows/f13-ci.yml/badge.svg)](https://github.com/sashank33v/codementor-ai/actions/workflows/f13-ci.yml)

[Live application](https://codementor-ai.pages.dev) · [Architecture](#system-architecture) · [Local setup](#getting-started) · [Documentation](#technical-documentation) · [Limitations](#current-limitations)

> **Project status:** Deployed portfolio MVP. Cloud guided learning, AI review, code execution, RAG mentoring, progress tracking, and GitHub publishing have been demonstrated. Final database credential rotation and post-migration regression verification are release checks, not assumed complete. Free-tier services can cold-start after inactivity.

## Overview

CodeMentor AI helps developers move beyond simply obtaining AI-generated answers. It combines an interactive code editor, structured AI feedback, executable coding exercises, retrieval-augmented mentoring, and progress analytics in a single learning environment.

The platform is designed to encourage independent problem-solving: developers write their own solutions, receive explanations of mistakes, test proposed improvements, revisit weak concepts, and optionally publish verified work to a GitHub portfolio.

### Problems addressed

| Problem | CodeMentor AI approach |
| --- | --- |
| AI answers can encourage passive copying | Guided practice, hints, and mistake-driven learning |
| Code suggestions may be incorrect | Test-based verification of supported corrections |
| Generic AI feedback lacks technical context | Curated programming knowledge retrieved through RAG |
| External LLM APIs can fail or exceed quotas | Bounded retries, provider fallback, and durable usage accounting |
| Learning progress is difficult to measure | Submission history, topic performance, activity heatmap, and mistake notebook |
| Practice work rarely becomes portfolio evidence | Explicitly approved GitHub branch, commit, and draft PR creation |

## Core features

| Module | Capabilities |
| --- | --- |
| Code Playground | Monaco editor, Python/Go/JavaScript execution, standard input, output, errors, runtime and memory results where reported |
| AI Code Review | Structured findings, explanations, complexity and quality feedback, suggested corrections, test-based verification and application to the editor |
| Coding Challenges | AI-generated exercises with reference solutions, public examples, hidden test cases, and validation before publication |
| Guided Practice | Practice sessions, automated grading, hints, submission history, and learning-oriented feedback |
| Strict Practice | Local trusted execution configuration, independent practice and UI restrictions; not available as a secure public-cloud exam mode |
| AI Mentor | Context-aware tutoring, English/Telgish explanations, source-grounded technical guidance and conversation history |
| Knowledge Engine | Document parsing, chunking, local embeddings, hybrid retrieval, reranking and source citations |
| Learning Analytics | Dashboard, topic-level progress, acceptance metrics, mistake notebook and activity heatmap |
| GitHub Integration | Fine-grained PAT connection, repository sync, source import, activity tracking, approved solution/fix publishing through draft PRs |
| Account Management | Authentication, session refresh and revocation, protected routes, preferences |
| LLM Operations | Gemini/Groq adapters, optional local Ollama, bounded fallback, token ledger, usage budgets, concurrency limits and telemetry |

## System architecture

```mermaid
flowchart TD
    U[Developer] --> FE[React + TypeScript + Monaco]
    FE --> EDGE[Cloudflare Pages / same-origin API proxy]
    EDGE --> GO[Go / Gin REST API]
    GO --> DB[(Neon PostgreSQL + pgvector)]
    GO --> AI[Python / FastAPI AI Service]
    AI --> DB
    AI --> RAG[Hybrid retrieval + local ONNX embeddings]
    RAG --> DB
    AI --> GEM[Gemini]
    AI --> GROQ[Groq fallback]
    GO --> EXEC[OnlineCompiler.io cloud execution]
    GO --> GH[GitHub REST API]
    GO -. OTLP metrics and logs .-> OBS[Grafana Cloud]
    AI -. OTLP metrics and logs .-> OBS
```

The Go backend owns authentication, business logic, user-scoped persistence, practice lifecycle, grading orchestration, and external execution/GitHub integration. The Python service owns LLM orchestration, structured response validation, retrieval and embeddings. PostgreSQL is the shared durable data layer. The frontend communicates with the backend through same-origin API routes; privileged AI operations require a separate internal service credential.

The local execution architecture can instead use a private gateway and gVisor-based isolation boundary. That executor is not deployed as part of the public free-tier cloud environment.

### Technology stack

| Layer | Technologies |
| --- | --- |
| Frontend | React 19, TypeScript, Vite, Monaco Editor |
| Backend | Go 1.26, Gin, pgx, JWT |
| AI service | Python 3.12, FastAPI, Pydantic, httpx, asyncpg |
| Database | PostgreSQL 16, pgvector, Goose SQL migrations |
| Generative AI | Gemini, Groq; optional local Ollama adapter |
| Embeddings | BAAI/bge-small-en-v1.5, ONNX Runtime, 384-dimensional vectors |
| Retrieval | PostgreSQL full-text search, cosine similarity, reciprocal rank fusion, metadata filtering |
| Execution | OnlineCompiler.io (cloud), private execution gateway / gVisor (local) |
| Infrastructure | Docker, Docker Compose, Cloudflare Pages, Render, Neon |
| Observability | OpenTelemetry, Grafana Cloud, Prometheus-compatible metrics, Loki |
| CI and testing | GitHub Actions, Go race tests, pytest, Node test runner, TypeScript type checks |

## AI engineering

### Provider orchestration and usage control

```mermaid
flowchart LR
    A[Internal task request] --> B[Validate input and prompt]
    B --> C[Reserve attempt budget]
    C --> D[Primary: Gemini]
    D -->|Valid result| E[Validate structured output]
    D -->|Eligible failure| F[Bounded retry / Groq fallback]
    F --> E
    D -->|Safety refusal| G[Return refusal]
    E --> H[Persist usage and return result]
    F -. attempt metrics .-> I[(PostgreSQL usage ledger)]
    D -. attempt metrics .-> I
```

- Provider-neutral adapters separate application logic from model-specific HTTP APIs.
- Versioned prompts and local schema validation reduce malformed AI output.
- Timeouts, bounded retries, fallback, and concurrency controls limit failure propagation. Explicit safety refusals do not trigger fallback.
- Each provider attempt is recorded in PostgreSQL with latency, outcome, and reported token usage. Missing token counts remain unknown rather than being fabricated.
- Daily attempt budgets are durable across process restarts. An attempt budget is not a guaranteed monetary or token spending cap.
- Cloud deployment uses Gemini and Groq. Ollama is optional for a separately configured local instance.

### Retrieval-augmented generation (RAG)

```mermaid
flowchart TD
    A[Approved programming notes / documents] --> B[Parse and chunk]
    B --> C[Local ONNX embedding model]
    C --> D[(pgvector + full-text index)]
    Q[Developer question] --> E[Query embedding + lexical search]
    D --> F[Filtered vector and lexical candidates]
    E --> F
    F --> G[Rank fusion, filtering and deduplication]
    G --> H[Retrieved excerpts + source IDs]
    H --> I[LLM grounded response]
    I --> J[Validate citation labels]
    J --> K[Answer with source references]
```

The curated knowledge corpus starts with Go, Python and JavaScript material. Documents are parsed, chunked with overlap, embedded locally on CPU, and stored with source metadata. Retrieval combines filtered exact cosine similarity with PostgreSQL full-text search; reciprocal rank fusion and relevance checks select the context passed to the model. This avoids embedding API calls and limits irrelevant prompt context. The small corpus currently uses exact vector retrieval rather than approximate HNSW search.

When no suitable evidence is retrieved, the grounded answer path returns insufficient context instead of forcing an unsupported answer. Citation labels are validated against retrieved sources; this does not guarantee semantic correctness of every generated claim.

### Code review and practice workflow

1. The developer submits code or starts a generated challenge.
2. The backend validates the request and sends a structured AI task to the AI service.
3. The AI service produces findings, explanations, suggestions or a candidate exercise.
4. Supported code paths are executed against defined test cases. Generated reference solutions must pass validation before the exercise is accepted.
5. The platform stores the outcome, feedback and progress information. Passing verified corrections can be applied to the editor.
6. An accepted solution or verified fix can be previewed for GitHub publishing; explicit approval is required before remote writes.

A successful test run demonstrates behavior on those cases, not a proof of general correctness or security.

## Database design

The schema is managed with 14 versioned Goose migrations and includes 31 public tables in the deployed database (including migration metadata).

| Domain | Data |
| --- | --- |
| Identity | Users, preferences, authentication sessions and refresh tokens |
| Learning | Languages, questions, reference solutions, test cases, practice sessions, submissions and test results |
| Review and mentoring | Code reviews, findings, suggestions, citations, mentor turns/messages and mistakes |
| Knowledge | Embedding models, knowledge sources, documents and vector chunks |
| AI operations | Provider attempt records and question generation attempts |
| GitHub | Connections, repositories, observed activity and publishing jobs |

The cloud database has separately provisioned backend and AI runtime roles with verified table-specific grants and TLS logins. Administrative migrations and corpus ingestion remain operator tasks. Full cutover and credential rotation must be confirmed on the deployed services; table-level separation does not imply row-level security.

See [database architecture](docs/database-architecture.md) and [migration instructions](backend/migrations/README.md).

## API overview

The public backend uses `/api/v1`; application routes require authentication where appropriate. Internal AI endpoints are protected by a separate bearer credential.

| Service | Method | Endpoint | Purpose |
| --- | --- | --- | --- |
| Go | GET | `/api/v1/health` | Liveness |
| Go | GET | `/api/v1/ready` | Dependency readiness |
| Go | GET | `/api/v1/llm/status` | Authenticated AI capability status |
| Go | GET | `/api/v1/rag/status` | Authenticated knowledge engine status |
| Go | GET | `/api/v1/github/connection` | GitHub connection state |
| Go | POST | `/api/v1/github/repositories/sync` | Synchronize authorized repositories |
| Go | POST | `/api/v1/github/publish-jobs` | Prepare publication preview |
| Go | POST | `/api/v1/github/publish-jobs/:id/approve` | Approve a specific publishing job |
| AI | GET | `/health` | Liveness |
| AI | GET | `/ready` | Readiness |
| AI | GET | `/internal/llm/status` | Internal provider status |
| AI | POST | `/internal/llm/generate` | Internal structured generation |
| AI | POST | `/internal/rag/retrieve` | Retrieve relevant evidence |
| AI | POST | `/internal/rag/answer` | Generate a grounded answer |

For complete feature-specific contracts, consult the [technical documentation](#technical-documentation).

## Repository structure

```text
codementor-ai/
├── backend/                 # Go API, domain services, SQL migrations
├── ai-service/              # FastAPI, LLM adapters, RAG and tests
├── frontend/                # React UI, Monaco, Pages proxy and tests
├── execution-engine/        # Local private execution gateway
├── infrastructure/          # Docker Compose and observability assets
├── scripts/                 # Setup, verification and release tooling
├── docs/                    # Architecture and feature design documents
└── .github/workflows/        # CI and executor validation workflows
```

## Getting started

### Prerequisites

- Git, Docker Engine/Desktop and Docker Compose v2
- Node.js 22.12+ and npm
- Python 3.12 (model setup and optional AI development)
- Go toolchain matching `backend/go.mod` for native backend development
- Optional Gemini/Groq credentials for real inference

### 1. Clone and configure

```bash
git clone https://github.com/sashank33v/codementor-ai.git
cd codementor-ai

# Create configuration only if it does not already exist.
(umask 077; cp -n infrastructure/.env.example infrastructure/.env)
```

Edit `infrastructure/.env` locally. Replace the sample PostgreSQL password and JWT secret with strong values. A hex-only password avoids URL escaping issues in the development Compose configuration. Generate independent 32-byte hex secrets with `openssl rand -hex 32`. Do not commit `.env` files or reuse production credentials locally.

### 2. Download the embedding model

```bash
python3 scripts/download_f5_model.py ai-service/models/f5
```

The installer downloads artifacts from a pinned model revision and checks the ONNX model SHA-256. Model artifacts are not committed to Git.

### 3. Start database and application services

```bash
cd infrastructure
docker compose up -d --build
docker compose ps

curl --fail http://127.0.0.1:8080/api/v1/health
curl --fail http://127.0.0.1:8000/health
```

Compose starts PostgreSQL/pgvector, applies migrations using a one-shot job, and starts the API and AI service. Real LLM calls and local trusted execution are disabled by default. This development configuration binds service ports to loopback and is not a public deployment template.

To ingest the bundled knowledge corpus into the local database, run from `infrastructure/`:

```bash
docker compose exec -T ai-service python -m app.rag.ingest
```

Use only approved, trusted source material for ingestion.

### 4. Start the frontend

In a separate terminal, from the repository root:

```bash
cd frontend
npm ci
npm run dev
```

Open **http://127.0.0.1:5176**. Vite proxies `/api/v1` to the local Go backend.

### Configuration reference

| Variable | Purpose |
| --- | --- |
| `DATABASE_URL` | PostgreSQL DSN for each service; generated from Compose settings locally |
| `JWT_SECRET` | Backend authentication signing secret |
| `AI_SERVICE_URL` | Backend-to-AI service address |
| `LLM_ENABLED` | Explicit opt-in for model calls |
| `LLM_INTERNAL_TOKEN` | Shared internal AI bearer credential; identical in backend and AI |
| `LLM_PROVIDER_ORDER` | Ordered provider chain, e.g. `gemini,groq` |
| `LLM_DAILY_ATTEMPT_LIMIT` | Daily UTC attempt budget |
| `GEMINI_API_KEY`, `GEMINI_MODEL` | Gemini credentials and model selection |
| `GROQ_API_KEY`, `GROQ_MODEL` | Groq credentials and model selection |
| `OLLAMA_BASE_URL`, `OLLAMA_MODEL` | Optional local model endpoint |
| `RAG_MODEL_DIR` | Local embedding model directory |
| `GITHUB_TOKEN_KEY` | Separate 32-byte AES-256-GCM encryption key, hex encoded |
| `EXECUTION_DEV_ENABLED` | Enable trusted local execution only with configured private gateway |
| `EXECUTION_GATEWAY_URL`, `EXECUTION_GATEWAY_TOKEN`, `EXECUTION_CA_B64` | Private executor address and authentication/TLS settings |
| `ONLINECOMPILER_ENABLED`, `ONLINECOMPILER_API_KEY` | Cloud execution provider opt-in and key (backend) |
| `ONLINECOMPILER_REVIEW_ENABLED`, `ONLINECOMPILER_PRACTICE_ENABLED` | Cloud review/practice verification opt-ins |
| `CODEMENTOR_OTEL_ENABLED`, `OTEL_SERVICE_NAME` | Cloud telemetry opt-in and service identity |
| `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_EXPORTER_OTLP_PROTOCOL`, `OTEL_EXPORTER_OTLP_HEADERS` | OTLP transport and secret authorization configuration |

Use the checked-in `.env.example` files as the baseline. Configure provider model names available to your account, set matching internal credentials, and enable LLM calls only when you accept provider quotas and possible costs. The base development Compose file does not automatically configure external cloud execution or telemetry; use the relevant service configuration and guides. For local execution prerequisites, see [execution-engine/README.md](execution-engine/README.md).

## Cloud deployment

| Component | Platform | Public entry point |
| --- | --- | --- |
| Frontend and API proxy | Cloudflare Pages | [Application](https://codementor-ai.pages.dev) |
| Go API | Render | [Health](https://codementor-backend-ip6k.onrender.com/api/v1/health) |
| AI service | Render | [Health](https://codementor-ai-service-yi2r.onrender.com/health) |
| PostgreSQL + pgvector | Neon | Private connection credentials |
| Metrics and logs | Grafana Cloud | Private operator dashboards |
| Cloud code execution | OnlineCompiler.io | Server-side integration |

The public deployment runs independently of the developer's local computer. It was configured around free-tier hosting and provider quotas; continued free availability, capacity and response times depend on provider policies and actual usage.

### Deployment configuration

- **Database:** Apply migrations with an administrative connection before starting application services. Use separate restricted runtime DSNs with verified TLS, rather than migration credentials, for normal operation.
- **Backend:** Build from `backend/` with [`scripts/f13_release/recipes/backend.Dockerfile`](scripts/f13_release/recipes/backend.Dockerfile), using the repository's documented base-image configuration. Health check: `/api/v1/health`.
- **AI service:** Build from `ai-service/` with [`scripts/f13_release/recipes/ai.Dockerfile`](scripts/f13_release/recipes/ai.Dockerfile). Configure the embedding model directory and shared internal token. Health check: `/health`.
- **Frontend:** Cloudflare Pages project root `frontend`, Node.js 22, build command `npm run check`, output `dist`. The checked-in Pages function implements the same-origin API proxy; review its upstream configuration for another deployment.
- **Operations:** Keep credentials in hosting secret settings. Deploy backend and AI services deliberately, confirm readiness and authenticated functionality, and retain a safe rollback configuration. Never expose the private local executor through a public tunnel.

See the [release tooling](scripts/f13_release/README.md) and [cloud observability guide](infrastructure/observability/cloud/README.md) for additional configuration. The earlier [local staging guide](docs/f13-release-foundation.md) describes a separate, credential-free rehearsal, not the current public hosting configuration.

## Observability and reliability

Go and Python services export sanitized application metrics and structured events through OTLP/HTTP to Grafana Cloud. Prometheus-compatible metrics support request-rate and latency dashboards; Loki provides centralized operational logs.

| Signal | Purpose |
| --- | --- |
| HTTP request rate, status and p95 duration | Detect traffic changes, errors and slow requests |
| Process CPU and RSS memory | Monitor service resource usage |
| Provider attempt outcomes and latency | Investigate LLM errors and fallback behavior |
| Known token counts and unknown-usage events | Understand provider usage without inventing missing values |
| Structured HTTP/LLM logs | Correlate application behavior and provider failures |

The repository includes an importable [Grafana dashboard](infrastructure/observability/cloud/dashboard.json). Alert thresholds are operational starting points, not an SLA. Free-tier sleep produces expected telemetry gaps. Distributed trace instrumentation is not implemented; process metrics are not full-container resource totals.

## Security and privacy

- JWT-protected application routes, session refresh/revocation and user-scoped data access.
- Internal AI bearer authentication, separate from user JWTs.
- TLS database connections and separate, restricted runtime role provisioning; migration/ingestion privileges remain administrative.
- GitHub fine-grained PATs are encrypted with AES-256-GCM; tokens are not sent to the LLM service. Publishing requires explicit approval of an exact preview and creates a draft PR, not a direct merge.
- Cloud execution requires consent before transmitting code and inputs to the external execution provider. Do not submit credentials, personal information or proprietary code to third-party execution or inference services.
- Local private execution uses an isolation gateway; the cloud provider is a distinct execution trust boundary and has not been independently audited by this project.
- Sanitized telemetry excludes raw prompts, source code, credentials and authorization headers from the instrumented events. This is not a guarantee about every hosting/provider log.
- Secrets are configured outside Git. Rotate any exposed credential promptly, update all dependent services, and verify the new deployment. Local GitHub disconnect does not revoke the remote PAT.

These controls are defense-in-depth measures for a portfolio application, not a certification of production security or multi-tenant isolation.

## Testing and CI

GitHub Actions runs frontend, backend and AI tests on pushes and pull requests targeting `main`. The CI workflow uses a disposable pgvector database, applies migrations, runs Go race tests, installs Python dependencies, and runs AI and gateway tests without real provider credentials. Model-dependent tests may skip if artifacts are absent.

Run the following from the repository root for local checks:

```bash
# Backend
(cd backend && go vet ./... && go test -race -count=1 ./...)

# AI service — isolated environment
(cd ai-service && python3 -m venv .venv && \
  .venv/bin/python -m pip install -r requirements.txt -r requirements-rag.txt && \
  .venv/bin/python -m pip check && \
  .venv/bin/python -m pytest -q -rs tests)

# Frontend
(cd frontend && npm ci && npm run check)

# Local execution gateway unit tests
(cd execution-engine && python3 -m unittest -v test_gateway)
```

Configure `CODEMENTOR_TEST_DATABASE_URL` to a **disposable, migrated test database** for DB-dependent backend tests. Never target production for destructive integration tests. See [CI workflow](.github/workflows/f13-ci.yml) for the exact runner configuration.

### Demonstrated validation

The development and deployment sessions demonstrated the following; these are historical checks, not an automatically refreshed test report:

| Area | Observed result |
| --- | --- |
| LLM providers | Live Gemini and Groq structured responses; controlled primary-provider failure followed by successful Groq fallback and Gemini restoration |
| Knowledge retrieval | Live Go, Python and JavaScript retrieval and mentor responses |
| Cloud execution | Python, Go and JavaScript programs ran successfully; error and timeout cases exercised |
| AI review | A failing correction case became passing after verification; verified change applied in the editor |
| Guided practice | One generated Python exercise accepted with 5/5 test cases, including public and synthetic hidden cases |
| GitHub publishing | Approved verified correction created a draft PR in a disposable repository; no automatic merge |
| Observability | Live HTTP, process and LLM metrics plus centralized structured logs |
| Database runtime roles | Provisioning, restricted grants, actual TLS login and pool smoke tests; deployed AI startup subsequently succeeded |

Latest credential rotation, deployed role identity, and post-migration functional regression must still be confirmed before declaring the security cutover complete. No production-scale load, penetration test, or independent external sandbox audit is claimed.

## Current limitations

- Render free-tier services may sleep; initial requests can be delayed. AI generation depends on provider availability and quota.
- Python, Go and JavaScript are the demonstrated execution and knowledge domains; universal language execution is not claimed.
- Strict timed practice with private execution is a local capability. Cloud guided practice is educational grading, not a tamper-proof examination environment. External execution receives submitted code and relevant test input and is subject to provider retention policies.
- The RAG corpus is small, English-first and manually curated. Citation validation is not a complete factuality evaluation; multilingual retrieval and broader benchmarks remain future work.
- Cloud execution concurrency and some quotas are process-local; LLM attempt accounting is database-backed. Multiple instances would require coordinated limits for process-local controls.
- Database privileges are table-level; no database row-level security or comprehensive production security certification is claimed.
- Current cloud image vulnerability/provenance verification, production recovery drills, full load tests and independent alert-delivery confirmation are not established by the demonstrated smoke tests.

## Technical documentation

| Topic | Reference |
| --- | --- |
| Database schema and design | [Database architecture](docs/database-architecture.md) |
| LLM adapters and usage control | [F4 — LLM foundation](docs/f4-llm.md) |
| Knowledge ingestion and retrieval | [F5 — RAG](docs/f5-rag.md) |
| Code review | [F6 — Review](docs/f6-review.md) |
| Question generation | [F7 — Questions](docs/f7-questions.md) |
| Practice and mentoring | [F8 — Practice](docs/f8-practice.md), [F9 — Mentor](docs/f9-mentor.md) |
| Learning analytics | [F10 — Progress](docs/f10-progress.md), [Heatmap](docs/f10-learning-heatmap.md) |
| GitHub integration and publishing | [F11 — GitHub](docs/f11-github.md) |
| Authentication and frontend | [F12 — Authentication](docs/f12-authentication.md), [Frontend design](docs/f12-frontend-design.md) |
| Private executor | [Execution engine](execution-engine/README.md) |
| Staging and CI | [F13 — Release foundation](docs/f13-release-foundation.md) |
| Cloud telemetry | [Cloud observability](infrastructure/observability/cloud/README.md) |

## Roadmap

- Complete final runtime credential rotation and post-migration end-to-end regression.
- Expand the approved programming knowledge corpus and establish retrieval/grounding benchmarks.
- Add distributed rate limiting and stronger abuse protection for scaled deployments.
- Evaluate dedicated cloud infrastructure for a privately isolated code executor.
- Extend distributed tracing, release image verification, backup/restore rehearsal and production-like performance testing.

## Author

**V Sai Sashank** — Developer and project maintainer

[GitHub](https://github.com/sashank33v) · [Portfolio](https://sashank.online/) · [Project repository](https://github.com/sashank33v/codementor-ai)

## License

No repository-wide license is currently declared. Third-party libraries, model artifacts and external services are subject to their respective licenses and terms. Review those terms before redistribution or commercial use.

---

CodeMentor AI is a learning-first engineering project built to explore full-stack development, generative AI, retrieval systems, reliable service orchestration, and practical software delivery.
