# Watch Later (Phase 3c.3a)

A dedicated remote-video-only account collection, independent of ordinary private
playlists and history. The native endpoints require the usual personal API key
and SID. No client-supplied account ID, playlist ID or metadata is accepted.

- GET `/api/v1/auth/watch_later`: 200 JSON `{ "videoCount": 0, "videos": [] }`
  (same video row format as private playlists, newest saved first, up to 500).
- PUT `/api/v1/auth/watch_later/:videoId`: empty body, 204. Uses existing public
  video metadata validation. Duplicate adds do not create another entry.
- DELETE `/api/v1/auth/watch_later/:videoId`: empty body, 204, including if absent.

No query parameters. Synthetic local IDs and private/unlisted/live/upcoming
videos are not accepted for addition. GET does not create persistent data.
Full collection returns 409 on adding a new item. No rename, reorder or delete-all
operation. Named playlists, even those named Watch Later, remain unchanged.

Schema v13 adds a separate bbolt bucket and PostgreSQL table. Back up the identity
DB before upgrading: older binaries reject v13; restore the pre-upgrade backup
if rolling back. Existing data is not imported. The normal credential/session
and permission checks remain transactional. Android/Web UI integration is later;
Videre continues to see only ordinary playlists. Run the full Go and race suites
plus PostgreSQL contract tests with a disposable DIRECTFIN_TEST_POSTGRES_URL.
