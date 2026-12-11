# F12.3 Authentication and onboarding

Uses existing F2 endpoints; no backend schema changes or extra npm packages.

Routes: `/` (public), `/login`, `/register`, `/app` (authenticated account overview), `/app/settings` (profile and learning preferences). Browser history navigation and direct URLs are supported by Vite's SPA fallback; production hosting must configure SPA fallback and same-origin `/api/v1` reverse proxy. Development remains loopback port 5176. The full dashboard and workspaces are subsequent checkpoints.

## API contracts

- POST `/api/v1/auth/register` with `display_name`, `email`, `password`; 201 creates account, then user signs in explicitly.
- POST `/api/v1/auth/login` returns access/refresh pair and user. POST `/api/v1/auth/refresh` rotates the refresh token; GET `/api/v1/auth/me` validates the session and resolves the current user. POST `/api/v1/auth/logout` revokes the session with bearer auth; 204 success.
- PATCH `/api/v1/users/me` updates `display_name`. GET/PATCH `/api/v1/users/me/preferences` and GET `/api/v1/languages` drive settings. Only execution+generation enabled languages are offered for new selections. Backend explanation languages are English and Telgish, not Telugu script. Registration password rule is 15–128 Unicode code points, max 512 UTF-8 bytes. Server remains authoritative.

## Security boundaries

Access token in memory; rotating refresh token in tab-scoped sessionStorage (not localStorage). A reload exchanges the refresh token and validates the user. Single-flight rotation within a page prevents simultaneous 401s from reusing the same token; an ambiguous failure clears the tab session instead of replaying a token. A duplicated tab can inherit the original tab's sessionStorage, and rotating the same token from two tabs can revoke the family under F2 replay protection. Sign in independently in new tabs; no cross-tab synchronization in this checkpoint. Session storage is JavaScript-readable and is not an XSS defense. Before public deployment evaluate HttpOnly Secure SameSite refresh cookies, CSRF protections, CSP, HTTPS and session hardening. No password, token or profile information in persistent localStorage, URLs or logs. Logout network failure clears locally but does not claim server revocation succeeded. Password reset, email verification and social login are not supported by existing F2 and are not shown.

## Validation

`npm run check` runs existing preference tests and new isolated auth transport tests, then TypeScript and Vite build. No real AI inference. Unit transport fixtures are synthetic. Browser acceptance with a local backend and Vite dev server: open `/app` while signed out, confirm `/login`; reject invalid credentials; use an existing test account; verify `/app` shows real name/email; reload and check authenticated restoration; save a profile name and learning preferences, reload settings; sign out, go back or directly open `/app`, confirm login guard; register a new disposable account if desired (it remains in local DB unless explicitly removed). Verify light/dark and 375px width. Never share credentials or token screenshots. No changes to infrastructure or existing account data unless the operator saves profile/preferences or registers a new account.
