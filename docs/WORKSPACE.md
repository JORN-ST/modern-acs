# Workspace user guide

## Navigation

The new independent Drive-inspired layout has a fixed desktop sidebar, responsive
mobile drawer, search bar and a separate, rounded content workspace. Dashboard
shows registered devices, CWMP successes/errors/rejections, recent devices,
runtime/model overview and the three model-field counters. Contact labels mean
last report within five minutes (Recent) or older (Stale), not verified connectivity.

Search filters device IDs locally; pagination uses 25 rows, and device IDs can
be sorted. Select a row's device button to inspect key model values and the
latest telemetry per parameter. The drawer closes after selecting a section.
Status shows raw JSON. Live telemetry lists the latest samples, with average
RSSI and temperature computed only over the returned samples.

## Localization

The header language selector offers EN, PL, DE, 中文 (Simplified Chinese) and ES.
The chosen locale is persisted locally; number and time formats follow the locale.
Technical parameter paths, protocol values, serial numbers, raw server JSON and
server-provided error details remain unchanged. The UI translation file is
www/translations.js, with text keys and four non-English translations.

## Forms

The Add ONT form preserves the existing serial, LAN IP/mask, DHCP flag, WAN mode,
WAN/LAN VLAN and PPPoE username API contract. It displays success/error and
prevents repeat submission while a request is pending.
Backup downloads the existing .db file. Restore requires explicit confirmation
and stages the SQLite file; the current server endpoint does not itself
implement a PostgreSQL database restore. Do not treat this as a complete
production backup or restore workflow.

## Access and tests

The app is served by the native ACS HTTPS server. Keep it on a trusted private
network. Do not use Tailscale Funnel or a public port forward for this development
dashboard; the current backend does not enforce production-grade authentication.
Use a properly trusted certificate for normal browser access. Static files are
served directly from www, while field throughput requires the 0.2.2+ Go binary.
Use Playwright tests with mock API responses for regression checks; never test
add/restore against a live production device.

## Model field explorer (0.2.4)
Open Devices, select the ONT's ID, and browse the **Model field explorer**.
The initial view opens Device. and lists immediate groups such as DeviceInfo,
IP, Ethernet and WiFi, when values have actually been received. Group tiles
show descendant field counts. Click an object or numbered instance to drill down;
breadcrumbs let you return to any ancestor or All fields. Numeric instance
groups sort numerically by digit length then name. Search matches parameter
paths recursively within the current group; return to All fields for global
search. Group and field pages are independent (50 rows per page); refresh
explicitly obtains the latest snapshot. Empty groups and unavailable values are
not fabricated. Values are read-only; existing key-parameter and telemetry
panels stay available below the explorer.

Empty text and database NULL are distinguished; recognized sensitive values are
hidden, and long returned values are marked truncated. Paths remain visible.
The heuristic redaction covers known password/key/secret/token/credential,
PIN/passphrase paths, encrypted values and URLs with userinfo. This is not a
general secrets scanner or replacement for private-network access control.
