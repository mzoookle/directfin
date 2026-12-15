# Directfin YouTube playback progress (Phase 3a.2a)

The existing `GET /api/v1/auth/history` continues returning ordered video IDs. The existing key + SID authentication, permission checks, request bounds and HTTPS rules apply to the extension. All progress endpoints are remote-video only; synthetic local music IDs are rejected.

- `GET /api/v1/auth/history/{videoId}/progress`: read `{ "positionMs": 0, "durationMs": 0 }` if absent. No lease is disclosed.
- `POST /api/v1/auth/history/{videoId}/progress`: empty body, called after actual playback begins. Atomically records the video at the top of history and returns previous progress plus a new `lease` (32 hex characters). Sequence starts at zero (omitted). A newer start invalidates the old lease.
- `PUT /api/v1/auth/history/{videoId}/progress`: JSON `{ "positionMs": 45000, "durationMs": 120000, "lease": "<returned lease>", "sequence": 1 }`. Increment sequence for each checkpoint. Successful write returns 204. 409 means the lease/sequence is stale or history was deleted; stop writing for that playback. An identical retry is accepted. Position and duration are milliseconds; duration 0 means unknown. Completion is represented by position 0. Clients should throttle periodic writes and send final pause/close checkpoints, not start a new lease after a conflict.

Legacy add/list/delete/clear remain compatible. Delete, clear and history-cap eviction remove progress in the same transaction, including legacy Web and Videre deletes. Playback progress is account-scoped. The Android integration and Web player progress support are separate changes; existing Web and Videre clients do not send resume positions.

## Database and validation

Schema v12 adds a separate progress bucket/table; existing history data remains unchanged. Back up the identity database before testing, including PostgreSQL and bbolt. Older binaries reject schema v12, so rollback requires restoring the matching pre-upgrade database backup (or a separately reviewed migration). Use a disposable database for tests and do not point an older binary at the upgraded database.

Run `go test ./internal/identity ./internal/api/invidious ./internal/server`, `go test -race ./...` and `go vet ./...`. Set `DIRECTFIN_TEST_POSTGRES_URL` to a disposable PostgreSQL database to run the existing dual-driver history contract with its new progress assertions.
