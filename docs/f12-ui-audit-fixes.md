# F12.4 UI audit fixes

Based on 69 passing local browser checks and 20 supplied screenshots. This is a targeted patch, not a production security certification.

- Validate acceptance rate with the database rounding policy and ensure reporting timestamp matches the last UTC day.
- Bound existing auth/progress/preferences/language requests; future long-running execution and LLM routes need task-specific deadlines.
- Reject malformed email while accepting the local test domain.
- Preserve the selected calendar date in view on resize; add accessible previous/next-day and Latest buttons and scroll instructions.
- Improve mobile square size (dense calendar still uses small cells; alternative 44px controls are provided), empty-state layout, long-name wrapping, email wrapping, difficulty capitalization and separate confirm-password visibility.
- Existing auth/heatmap APIs, dependencies and database unchanged.

Re-run npm check and browser audit. Confirm latest date visible at 320/375px on initial render and desktop-to-mobile resize; keyboard movement; controls; long names; dark/light; exact 365 counts. Review sanitized report.json for console/HTTP/network events. Production session-storage security and unfinished workspaces remain out of scope.
