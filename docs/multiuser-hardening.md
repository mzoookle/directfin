# Multiuser hardening: authentication read admission and Cast metrics

Phase 7a introduces no database migration, new dependencies, or required configuration.

The shared identity service allows at most 32 concurrent session resolution,
permission lookup and music credential read operations. These are operation
slots, not active user or stream limits. A request that cannot acquire a slot
fails temporarily (HTTP 429 with Retry-After: 2 in media adapters). Session
resolution and policy reads each release their slot before the next operation.
Password hashing retains its existing separate concurrency and rate limits.
This is per process; it is not distributed rate limiting or a complete flood
protection solution.

Each admitted operation uses a child context with a maximum five-second
budget. An earlier caller deadline is preserved. Canceled or expired reads
cannot authorize access even if a backend returns a result. PostgreSQL queries
honor context cancellation. bbolt lock acquisition is not itself cancellable;
its transaction checks and the service's final context check prevent a late
result from authorizing, but the slot can remain occupied until the lock is
released. The new limits do not cover all database writes or OIDC operations.
No authorization cache, session lifetime, media timeout or grant format changes.

The Cast receiver routes now contribute to the existing active video/audio
request counters and the image route family. These counters count in-flight
HTTP requests (including range requests), not distinct playback sessions.
No per-user, per-track or per-grant labels are introduced. The existing metrics
bearer token still protects aggregate metrics.

Multiuser Plex and DLNA remain disabled. Legacy single-user mode is unchanged.
Use TLS for account and receiver credentials; do not expose raw URL queries or
Authorization headers in reverse-proxy access logs. Existing opened media
streams can finish after revocation; every subsequent protected request must
authenticate and authorize again.
