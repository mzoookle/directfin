# YouTube Web — Phase 3a

The Web History tab uses the existing Invidious history store when that feature
is enabled. No migration, API key, or new environment variable is needed.
The browser session and permissions are checked transactionally on every read
or write, with the existing same-origin CSRF check on POSTs. Videre continues
using its existing API and the same account records. Local synthetic music IDs
are excluded from Web history and cannot be removed through this interface.

A video is recorded after five seconds of actual played media (or completion of
a shorter video), at most once per watch page. Seeking or simply opening a page
is not a view. Failures do not interrupt playback. History has 12 entries per
page, with bounded best-effort metadata lookup and a removable ID-only fallback.
The shared format stores IDs, not playback positions, so resume synchronization
is not included. Removing a video removes its shared history entry; this
increment intentionally has no bulk clear or subscription/playlist mutations.

Validate both bbolt and a disposable PostgreSQL database; verify two-way Videre
history visibility, accounts without API keys, revoked sessions, permission
changes, remote-only filtering, CSRF rejection and progressive/DASH playback.
