# HTTP API and field counters

## Read APIs used in the workspace

| Method and path | Purpose |
| --- | --- |
| GET /api/status | Runtime, model, codec, devices, session counts |
| GET /api/devices | Device IDs, queue and last-seen timestamps |
| GET /api/telemetry | Latest telemetry samples |
| GET /api/device-telemetry?device=ID | Device-specific latest samples |
| GET /api/key-params?device=ID | Selected TR-181 values |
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
