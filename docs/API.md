# HTTP API and field counters

## Read APIs used in the workspace

| Method and path | Purpose |
| --- | --- |
| GET /api/status | Runtime, model, codec, devices, session counts |
| GET /api/devices | Device IDs, queue and last-seen timestamps |
| GET /api/telemetry | Latest telemetry samples |
| GET /api/device-telemetry?device=ID | Device-specific latest samples |
| GET /api/key-params?device=ID | Selected TR-181 values |
| GET /api/device-model?device=ID | Paginated read-only object groups and received fields |
| GET /api/field-rate | Model field window counters and total |
| GET /api/backup | Existing legacy SQLite file |

Write APIs: POST /api/ont (register/settings), POST /api/restore (stage legacy
SQLite), POST /api/model-values (TR-181 string map), POST /api/telemetry
(telemetry) and /cwmp (CWMP SOAP).

## Field throughput

POST /api/model-values receives a JSON device ID and map from parameter path
to value. In version 0.2.2, updates use one PostgreSQL transaction. Count
each map entry once **after successful commit**; repeated writes to the same
field count again. Failed/rolled-back writes count zero. JSON duplicate keys
collapse to the last value when decoded to a map. CWMP sessions and telemetry
samples are not included. Counters do not count unique fields in the database
or network bytes, and are not persisted across server restarts.

GET /api/field-rate returns JSON:

```json
{"last_second":123,"last_minute":4567,"total":98765}
```

The example is illustrative, not live data. The first two numbers count model
fields in the most recent 10 and 600 100-ms buckets (up to 100 ms quantization,
including the current partially elapsed bucket). The total is committed fields
since process start. Idle windows decay to zero without resetting the total.
The API returns Cache-Control: no-store; the browser reads it once a second.
Counters are mutex-protected, use a fixed-size 600-bucket ring and do not
allocate per field. Rate accounting is separate from network throughput.

## Errors

The frontend retains last successful dashboard data on partial API errors and
shows a connection warning. Unavailable rate values display a dash rather than
invented zero; a zero from the server is a valid observation.

## Device model browser (0.2.4)

GET /api/device-model?device=ID&prefix=Device.WiFi.&q=Channel&limit=50&offset=0&group_offset=0

- device: required, bounded non-control UTF-8 identifier.
- prefix: optional literal dotted object prefix (empty means all roots).
- q: optional case-insensitive substring search on paths, recursive below prefix.
  Without q, fields are direct children only; groups count all descendants.
- limit: 1 to 100, default 50. offset and group_offset are independent,
  nonnegative and capped at 1,000,000.
- The response includes device, prefix, search, limit, offset, group_offset,
  group_total, field_total, groups (name, prefix, count) and fields
  (path, value, redacted, truncated). Lists are always arrays; an unseen device
  or not-yet-created model_values table returns zero totals.
- Field values are limited to 2,048 characters in the response; redact
  sensitive paths, encrypted values and credential-bearing URLs before JSON
  serialization. Redacted and unknown values use null, with redacted flag
  distinguishing them; empty string stays empty.
- One read-only repeatable-read transaction supplies counts and pages from the
  same snapshot. Parameterized queries compare literal prefix and constrain
  device on every query. At most 100 groups and 100 fields per response.
  A five-second DB context bounds requests. No database or ONT writes.
- Invalid input: HTTP 400; non-GET: 405; storage unavailable: 503.
