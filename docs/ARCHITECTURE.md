# Architecture

The browser uses plain HTML, CSS and JavaScript. No CDN fonts, analytics or
runtime JS dependencies are required. www/index.html defines the workspace,
styles.css defines responsive layout, translations.js defines locale strings,
and app.js handles rendering, polling, pagination, and forms. API-provided
data are rendered with text nodes and DOM event listeners, not assigned to
innerHTML. Polling is non-overlapping; request timeout and stale device-detail
responses are handled.

The native Go backend serves www using an HTTP file server, exposes its existing
CWMP and JSON APIs, persists model values in PostgreSQL and integrates
libtrModern through cgo. The field counter is separate from the model store:
fields.go provides a mutex-protected bucket ring, HTTP endpoint and tests.
No existing protocol model or codec API changed.

The local native backend currently expects TLS certificate/key and DB connection
configuration. Private Tailscale access is appropriate for development only.
Production authentication, complete protocol conformance, reliable DB backups,
persistent traffic counters and deployment hardening remain separate tasks.

## Verification

Playwright runs the real browser UI against mock API routes. It covers the
desktop dashboard, rate display, device search and safe rendering, all five
language choices and persistence, mobile navigation, details, status/model pages,
mocked add/restore and backup, and partial error handling. Go unit tests verify
rolling counters, wraparound, concurrency and HTTP method restrictions. Doxygen
generates this HTML documentation from Markdown sources; Go APIs are documented
manually rather than claiming unsupported automated Go extraction.

## Per-device field explorer

A read-only PostgreSQL snapshot groups paths by the next literal object segment.
The UI fetches only the current page; explicit refresh and cancellation prevent
stale device/group responses. The backend returns JSON rather than interpolated
HTML and masks known sensitive patterns. The browser uses text nodes. Tests
cover subgroups, paging, literal wildcard characters, other-device isolation,
missing data and redaction using a session-local PostgreSQL temporary fixture.
