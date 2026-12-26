# modern-acs

![Go](https://img.shields.io/badge/Go-1.27-00ADD8) ![TimescaleDB](https://img.shields.io/badge/TimescaleDB-PostgreSQL-blue) ![Docker](https://img.shields.io/badge/Docker-compose-blue) ![License](https://img.shields.io/badge/License-PolyForm%20Noncommercial-red)


Go ACS server for TR-069 devices, based on libtrModern.

- Panel: https://100.94.125.103:8443/ via Tailscale, English mobile UI.
- Menu: Dashboard, Devices, Model, Status, Backup, Live telemetry, Add ONT.
- CWMP endpoint /cwmp with serial validation and rejection counters.
- Profiles per device group by OUI, LAN/WAN/VLAN settings,
  AES-256-GCM encryption of sensitive values.
- Database: TimescaleDB/PostgreSQL 17 in Docker, telemetry hypertable.
- ONT simulator for 1000 devices in tools/ont-sim.
- Tests: go vet, go test 8/8, scripts/ci.sh.

## HTTPS

Server runs on HTTPS port 8443 with TLS certificate cert.pem/key.pem
(TLS_CERT/TLS_KEY env). Self-signed for development.

## libtrModern integration

Go uses libtrModern through cgo: `import "C"` with
`-I/home/andrzej/libcwmp/include` and linking `libtrmodern.a`.
Calls: `trm_codec_parse` for SOAP parsing, `trmodern_version`
and model parameter count for status.
