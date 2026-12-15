# YouTube Web Watch Later

Requires the existing multiuser YouTube browser, history/account API, and schema v13 from Phase 3c.3a. No new configuration, storage schema, or API key is required for the browser.

- `/browse/youtube/?watch_later=1` lists 24 saved videos per page, newest first.
- `/browse/youtube/watch_later` accepts authenticated POST form mutations with the existing exact-Origin and double-submit CSRF checks. The form contains only `csrf`, `op` (`add` or `remove`), `video`, and `return` (`watch` or `list`). Redirect destinations are fixed local routes. A request with `Accept: application/json` gets 204 on success; ordinary form submissions get 303.
- The watch page loads saved state using the same WebPlaylists session/storage path as the native Watch Later API. A failed lookup disables the control without preventing playback. JavaScript updates the button without a page reload; no API key or SID is exposed.
- Save validates public remote video metadata; removal needs no upstream lookup. The account transaction rechecks current permissions and session. Ordinary playlists and local music remain separate.
- The list is refreshed on navigation/reload; there is no background polling. Concurrent mutations use explicit desired state, not blind toggles. A failed request can be retried idempotently.

Validation: `go test ./internal/api/web -run WatchLater -v`, `go test ./internal/identity -run WebPlaylists -v` (set `DIRECTFIN_TEST_POSTGRES_URL` to a disposable database for PostgreSQL), `node scripts/test-youtube-watch-later.cjs`, then the full build, tests, race tests and vet.
