# Remote-only playlist changes (ARVIO Phase 3c.2)

Existing API key + SID authentication and storage permissions are unchanged.
For remote-only clients, use DELETE `/api/v1/auth/playlists/:id?remote_only=true`
and PUT `/api/v1/auth/playlists/:id/videos?remote_only=true` with the existing
`expectedIndexIds` / `indexIds` JSON arrays. The flag is valid only on these two
operations. Any local track, including one hidden by library permissions, causes
403 before any mutation, inside the same storage transaction. A stale or incomplete
reorder remains 409. Older servers reject the unknown query parameter (400);
clients must never retry without the guard. Existing unguarded Videre requests
and web session rules are unchanged. No database migration is required.

Run the full Go suite and verify both storage engines. Test mixed playlists with
local permissions enabled and disabled, concurrent additions, repeated videos,
remote-only deletion/reordering, and existing client compatibility.
