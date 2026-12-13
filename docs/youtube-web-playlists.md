# YouTube Web — shared private playlists

Phase 3c uses the existing Videre playlist records in PostgreSQL or bbolt.
No schema changes, new keys, external services or runtime dependencies are needed.
The Playlists tab is available when existing Invidious playlist support is enabled.
Create and rename private playlists, add a video from its watch page, open a
playlist, play or remove individual entries, and delete remote-only playlists
with explicit confirmation. Mutations redirect to the affected playlist.

The Web session and permission are checked in the same storage transaction.
Only remote public videos may be added. Synthetic local tracks remain hidden;
removing one occurrence does not remove another occurrence. Whole-playlist
removal is denied if any hidden local track exists. Existing API operations
remain unchanged. Ordering, continuous playlist playback, and public playlist
sharing are outside this increment. Playlist details show 24 remote entries per
page; metadata is the existing stored snapshot, not an upstream playlist URL.

Test no-key users, both storage backends, shared playlist changes in both
directions, invalid CSRF, account isolation, and preservation of local tracks.
