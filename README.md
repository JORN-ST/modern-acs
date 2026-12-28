# Modern:ACS

Go ACS server for TR-069 devices based on libtrModern, with a responsive
network workspace and TimescaleDB/PostgreSQL telemetry.

**Current version: 0.2.4**.

- Drive-inspired independent visual design, desktop sidebar, mobile drawer,
  device search, pagination, device details, telemetry, status and forms.
- Selected-ONT field explorer: nested TR-181 groups, path search, paged fields, conservative sensitive-value redaction.
- Live model-field counts for the last approximately 1 second, 1 minute and
  process-lifetime total; successful committed model value updates only.
- UI languages: English, Polish, German, Simplified Chinese and Spanish.
  Choice stays in the browser; protocol identifiers and raw API JSON remain unchanged.
- HTTPS on port 8443; access through a private network such as Tailscale.
  A self-signed development certificate is not browser-trusted by default.
- CWMP endpoint /cwmp with serial validation; device profiles and model values.
- Legacy SQLite download/staging endpoints retained; not a full PostgreSQL backup.

## Build and verification

Go 1.27, libtrModern C library and PostgreSQL are required for the native ACS.
The existing cgo include/library location is configured in main.go. Provide
DATABASE_URL, TLS_CERT and TLS_KEY through your local environment. Never commit
credentials or keys.

```bash
go build -o modern-acs .
go test -race fields.go fields_test.go
# Model browser integration uses an isolated PostgreSQL temporary table:
# ACS_MODEL_TEST_DSN=<isolated test DSN> go test -race -run TestModelBrowser .
npm ci
npx playwright install chromium
npx playwright test
mkdir -p build/docs
doxygen Doxyfile
```

Doxygen HTML is generated at build/docs/html/index.html. The browser test suite
uses mocked APIs and never submits changes to a live ACS. The standalone counter
tests are independent of cgo. Existing backend CI and container limitations are
tracked separately; do not infer production readiness from a dashboard test.

[Workspace guide](docs/WORKSPACE.md) · [HTTP API and metrics](docs/API.md) ·
[Architecture](docs/ARCHITECTURE.md) · [Changelog](CHANGELOG.md) ·
[Roadmap](ROADMAP.md) · [Development policy](DEVELOPMENT_POLICY.md).
