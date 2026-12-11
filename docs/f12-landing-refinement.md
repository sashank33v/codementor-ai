# F12.2 landing-page refinement

A public product introduction with the approved graphite/emerald identity, theme persistence, responsive layout, an explicitly illustrative workspace, and feature showcases. All active navigation is section navigation or theme switching. Authentication routes and interactive coding features remain F12.3 and later; the landing page does not pretend to offer them. Example output and source snippets are illustrative, not execution results. No new dependencies or backend changes.

## Acceptance checks
- `npm run check` passes (preference tests, TypeScript, production build).
- At 1440px desktop, hero and workspace sit side by side with clear text hierarchy. At 375px and 320px, sections stack without document horizontal overflow.
- Features, How it works, Explore and logo navigate to their respective anchors. Theme toggle works and persists after reload.
- Verify dark and light colours, keyboard focus, readable mobile typography, and no browser console errors. Browser inspection is required; build success alone is not visual acceptance.
- Commit only after checks and approval. Preserve package-lock.json generated during foundation installation.
