# Changelog

## 0.2.4 — 2026-12-28
- Feature #7: selected-ONT TR-181 field explorer with hierarchical object/instance groups, path breadcrumbs, recursive path search and independent group/value pagination.
- Read-only bounded model browser API returns only received model values; distinguishes unknown, empty, redacted and truncated values.
- Conservative masking of known sensitive parameter names, encrypted values and credential-bearing URLs.
- PostgreSQL temporary-table integration tests and grouped browser regression in all five locale-capable UI modes.

## 0.2.3 — 2026-12-28
- Feature #4: English, Polish, German, Simplified Chinese and Spanish interface,
  locale formatting, persisted selector and localized client messages.
- Documentation #5: Doxygen HTML, UI guide, architecture and HTTP API reference.
- Development policy: issue-first workflow and one patch increment per feature.

## 0.2.2 — 2026-12-28
- Feature #3: committed TR-181 field counts over approximately one second, one
  minute and total since process start; real successful DB commits only.
- Transactional model value writes, bounded mutex-protected counters, regression
  and concurrency tests. No claim of wire throughput.

## 0.2.1 — 2026-12-28
- Feature #2: responsive Drive-inspired workspace, sidebar/drawer, device
  search, pagination, detail and telemetry panels, status and backup forms.
- Safer text rendering, error/empty states, refresh and mocked browser tests.

The above three feature increments are delivered together in v0.2.3.

## 0.2.0 — 2026-12-26
- Go ACS server, English mobile panel, TimescaleDB telemetry.
- Profiles per device group, LAN/WAN/VLAN, AES-256-GCM.
- Serial validation, rejection counters, 1000 ONT simulator.

## Unreleased
- CWMP Get/SetParameterValues against stored model values; queued Download/Reboot/Get/SetParameterValues delivered on the next Inform via POST /api/rpc.
- Device profiles are applied as SetParameterValues on Inform when the queue is empty.
- Backup/restore now use pg_dump/psql against TimescaleDB instead of a SQLite file.
- Optional mutual TLS: set TLS_CLIENT_CA to require client certificates.
