# F12 frontend design specification

Approved design: LeetCode-style workspaces + premium SaaS dashboard; Code + AI identity; Graphite/Emerald; default dark with optional light theme; top navigation; premium product landing page; balanced dashboard; professional resizable editor with collapsible contextual mentor; mobile Problem/Code/Tests/AI tabs; refined, reduced-motion-aware interactions.

## Editor defaults
JetBrains Mono, 16 px, 2-space tabs, line numbers on, minimap on, word wrap on, automatic bracket closing on. Configurable in later workspace settings. Single-source execution; no shell, multi-file execution or full IDE extensions.

## Feature delivery
- F12.2: React/TypeScript/Vite, local fonts, Lucide icons, shared theme tokens, brand, responsive public landing foundation and preference tests.
- F12.3: real registration/login/session lifecycle and authenticated navigation. No unsupported social login.
- F12.4: balanced dashboard with real CodeMentor 365-day UTC learning activity heatmap and streaks (not GitHub contributions), accurate empty/error states.
- F12.5: Monaco workspace with execution; resize and collapse panels; mobile tabs; per-user draft preservation and confirmation for reset.
- F12.6: review report, findings, original/corrected diff, real verification and explicit application of fixes.
- F12.7: AI custom generation and user-specific problem library; guided and strict sessions with server authority and hidden tests protected.
- F12.8: dedicated programming mentor and context-aware assistant, history, supported explanation languages, RAG citations, three guided hints, explicit external AI consent; unavailable in strict sessions.
- F12.9: learning intelligence, topic mastery with evidence thresholds, mistake notebook, independent/guided distinction and actual provider token usage.
- F12.10: optional GitHub PAT connection, repositories, import, activity and approved draft PR previews/history; no default-branch writes, no automatic merge, no OAuth or full GitHub contribution calendar.
- F12.11: responsive/accessibility/browser integration validation. F13 production deployment and hardening.

## Foundation scope and operation
The public preview is labeled illustrative. No authentication, editor execution or dashboard API is connected at this checkpoint; no fake metrics or functional claims from the preview. Theme preference persists locally; no credentials stored. The approved editor settings are exported as immutable defaults, not a mounted Monaco instance. The local-only Vite development server uses port 5176 and forwards /api/v1 to the existing loopback Go service on 8080. Production reverse proxy and security configuration are deferred. All dependencies are intended to be free/open-source. Node >=22.12; npm generates the lockfile on the target machine. Use `npm run check` and `npm run dev` in frontend. Commit the generated lockfile, not node_modules or dist. Dependencies/build/browser preview must be verified on the target machine before committing; registry unavailable in preparation environment. No backend/database/environment changes.
