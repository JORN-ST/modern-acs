# CWMP session lifecycle — WIP, target 0.2.5 [Testing]

Issues [#9](https://github.com/JORN-ST/modern-acs/issues/9) and [#10](https://github.com/JORN-ST/modern-acs/issues/10).
**Unverified development checkpoint — do not deploy, merge, or release.** Work
and tests were explicitly paused by the owner. The source below was formatted,
but not compiled or tested. Existing `main` and running installations remain
unchanged.

## Implemented scaffolding (not yet verified)

1. POST a namespace-aware CWMP Inform with a SOAP ID, DeviceId and typed
   ParameterList. The SOAP ID is correlation only; device identity is built
   from the actual OUI, ProductClass and SerialNumber with separator escaping.
2. Keep the parsed values in RAM; return InformResponse plus a random
   Secure/HttpOnly cookie scoped to /cwmp. The cookie binds the follow-up
   request to that session, not to an arbitrary device identifier from an
   HTTP header. This is not device authentication.
3. Empty POST with a valid cookie, no pending supported RPC and an active
   session triggers the intended atomic PostgreSQL transaction: completed
   session marker, device/session counters, typed model values. Only after a
   successful commit respond HTTP 204 and release the RAM buffer.
4. Unknown/expired/busy sessions are rejected; failure leaves the buffer
   retryable until expiry. Completed-cookie replay tombstones are bounded;
   the database session hash is intended to make ambiguous commit retries
   idempotent.
5. Intended memory bounds: 1 MiB SOAP, 4,096 parameters, 1,024 concurrent
   active sessions, 32 MiB retained buffer, 2-minute expiry, 32 in-flight
   requests, bounded completed-cookie tombstones. These are configuration
   defaults, **not measured limits**.
6. Existing JSON model-value endpoint remains separate and immediate.
   No RPC dispatcher exists yet; a pending legacy queue entry must prevent
   successful completion (501), not silently pretend RPCs were executed.
7. Existing database schema migration intends to add nullable `value_type`
   and `cwmp_completed`. The current value store still persists textual
   values; encryption-at-rest and credential handling need independent review.

## Remaining before merge

- Compile/test with Clang-backed cgo and Go 1.27.
- Update the existing demo ONT simulator and old Inform-only unit test, which
  currently emit legacy namespace-less/underspecified XML and expect a device
  to be persisted immediately. Those fixtures **are incompatible** with the
  intended session protocol.
- Review namespace, SOAP array/type and lexical edge cases, large inputs and
  parser admission/concurrency limits; test legal mustUnderstand headers,
  different device vs SOAP IDs, exact response correlation, typed 123-value
  GPON fixture, two isolated and conflicting sessions, pending unsupported RPC,
  expiry, malformed/unsolicited requests and reconnect/retry/aborted flows.
- Integration tests: no model writes before terminal POST; rollback on any
  field-write failure; successful transaction writes actual types and exactly
  one session; no replay duplicates, counters only after commit; test on a
  fresh separate PostgreSQL database.
- Review retained sensitive values, authentication requirements, session hash
  retention and rate limiting before production, then update README, API
  docs, version/package manifest/UI, changelog, and CI. The testing build
  must not be released until acceptance passes.
- Run native and hosted CI against exact candidate (including race detector),
  then close issues only after successful verification. Do not disturb live
  baseline benchmark installations.

Reference: [Broadband Forum TR-069 Amendment 6 Corrigendum 1](https://www.broadband-forum.org/pdfs/tr-069-1-6-1.pdf).
