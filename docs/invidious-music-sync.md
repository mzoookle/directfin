# Videre account and music synchronization

Directfin's Invidious listener supports account-bound history, subscriptions,
subscription feeds and private server playlists. These use the same Directfin
identity on every device, not the upstream Invidious account. The optional
music catalog headers select discovery sources; they do not create a second
identity or filter explicitly opened server playlists.

## History views

Back up the identity database before upgrading. On first startup PostgreSQL and
Bolt advance to schema 14, including deployments with history disabled. Stop
older writers before upgrading. To roll back to v1.6.0 restore the pre-upgrade
backup with the older binary.

Keep `DIRECTFIN_INVIDIOUS_HISTORY=true`. Deploy the Directfin update first so
the browser account history routes allow the catalog header during preflight.
ARVIO Web and Android/TV send `X-Directfin-Catalog: video` for Directfin history
and progress. Videre Video can use the same header for video-only history.
Unmarked clients keep combined history. In Videre, create a second named connection
to the same listener with the same API key and Cookie Login. Add
`X-Directfin-Catalog: music` only on that connection and select it as the Music
instance. Preserve this header on the proxy's authenticated history routes.
The optional music source header controls discovery independently.

Videre builds history requests from the saved account's headers. For tracks
without an account binding it can use the profile's currently selected server.
If a fresh song still lands in Video, use a separate Videre profile for Music
with the marked connection selected as its main server. Both profiles can use
the same Directfin identity. One shared, unmarked connection cannot distinguish
audio listening from video watching. Device-only playback may have no server
history. No content inference or upstream metadata lookup classifies a play.

In Directfin Web open **YouTube → History** and select **Video**, **Music**
or **Combined**. Web lists remote entries only. Test with two previously
unplayed IDs, one from Videre Music and one from ARVIO. Play more than 10%
of the song, allow Videre to sync and refresh. Check that each is in its own
view, both appear in Combined, and ARVIO shows only the video. Playing a song
as a video in Directfin Web creates a video entry too.

### API behavior

- Unmarked reads and removals default to `combined` for compatibility.
  The catalog marker selects the corresponding view for that connection.
  The `view=video|music|combined` query on history GET or DELETE overrides
  the default and marker. This applies to native and browser account routes.
- POST stores remote IDs as video unless the connection sends the music marker.
  Synthetic local music IDs are always music and require existing permissions.
  Progress operations belong to video playback. Existing unmarked remote IDs
  remain in Video even if they were songs. No past records are guessed or erased.
- Each view filters before pagination. A recording played both ways has two
  independent entries. Combined shows each ID once in most-recent order.
  Removing or clearing in Combined removes both types. Removing music alone
  preserves video resume. The shared limit is 1,800 entries, newest first.
- Storage uses an internal `m:` prefix for remote music in the existing array.
  The API still returns ordinary ID strings. Authentication and access checks
  are unchanged.

## What synchronizes

| Feature | Behavior |
| --- | --- |
| Watched recording IDs | Server history; not playback offsets |
| Channel subscriptions and local artist subscriptions | Server subscriptions |
| Subscription feed | Derived on demand from current subscriptions |
| Private server playlists and ordered occurrences | Server playlists |
| Playlist rename and reorder | Server API; Videre currently edits only device-local playlists this way |
| Native Music Likes, saved songs, saved albums, saved artists and playlist bookmarks | Device/profile-local Music library |
| Music playlist pins, artist aliases, playback queue, downloads and preferences | Not synchronized by the Directfin Invidious API |

This distinction is based on Videre's `lib/music/services/music_library_service.dart`
(`setSongLiked`, `save`, `_write`), `lib/music/views/components/music_library_actions.dart`
and `lib/service.dart`. The Music library serializes its entries and likes into
local profile settings under `music-library-v1`; it does not call an Invidious
favorites endpoint. The regular subscription operation is separate from a Music
artist bookmark. Native Music playlist save operations may create device-local
playlists rather than server playlists.

## Synchronized favorites using private playlists

1. On each device, configure the same Directfin account API key in
   `X-Directfin-API-Key` and sign in with Videre's Cookie Login. Use `directfin`
   as the username and the dedicated Invidious key as the password, not the
   Directfin Web or identity-provider password. The server requires the key
   and valid session cookie for account operations.
2. In Videre's regular playlist interface, create a **server-side private**
   playlist named e.g. `Favorites`. Add playable local or remote recordings.
   If starting with a device-local playlist, use Videre's server-copy operation
   where available and choose a private destination. Check the resulting server
   playlist before deleting any local copy. Device-only file IDs cannot be
   added to the server.
3. Open or refresh the server playlist list on the second device signed into
   the same Directfin account. Open the playlist and verify its contents and
   playback. The playlist title is arbitrary; `Favorites` is not a special ID.
4. Add/remove entries using the server playlist interface, or use the existing
   API described in [Private Invidious playlists](invidious-playlists.md).
   Playlist additions allow duplicates; remove the selected occurrence by
   its stable entry ID. Use the authenticated API for rename/reorder where
   the client lacks those controls.

The native Music heart button does not write to this playlist, and adding a
track to it does not change Videre's native Likes. Saving an album bookmark
is not equivalent to copying the album's playable tracks into a server playlist.
There is no automatic import, two-way merge or background synchronization of
native Music Likes. Videre's backup/restore may transfer local profile data;
that is a manual client operation, not server synchronization. Review backup
contents for credentials and account bindings before moving or sharing them.

## Future native Music synchronization

Native Likes/bookmarks synchronization requires a Videre client feature or
upstream agreement on a protocol. A future design should scope state by account
and catalog source, preserve restricted recording bindings, reconcile edits and
removals across devices, and avoid sending private IDs or credentials upstream.
Do not treat local setting blobs, playback grants, or downloaded files as
portable server account state. Do not silently convert device-local favorites
into public YouTube playlists.

No new database schema, server endpoints or environment variables are required
for the private-playlist workflow. Keep HTTPS in production; the existing HTTP
history override is for isolated testing only. Unsupported account routes remain
local errors rather than being sent to the upstream instance.
