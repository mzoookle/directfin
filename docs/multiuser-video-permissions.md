# Phase 6a.2a: Jellyfin and Emby library enforcement

Requires the Phase 6a.1 schema v7 permission foundation. No migration or new configuration.
The Movies and TV Shows permissions now apply to the multiuser Jellyfin and Emby adapters,
including direct IDs, artwork, playback info, streams and signed playback grants. An excluded
item is treated as not found. Listings are filtered before sorting, counts and pagination.
Policy lookup errors fail closed; accounts can still authenticate and use account endpoints.
A policy change invalidates previous media sessions and their grants through the existing revision
mechanism. A newly authenticated session is still restricted to its current policy. Each request
pins one immutable index snapshot; filtered views are cached by snapshot and video mask, not user.
An in-flight response authorized before a policy change may finish; new requests are rechecked.

Phase 6a.2b extends this policy to Web and Subsonic/OpenSubsonic. See
`multiuser-music-permissions.md`. Plex, Cast and DLNA remain unavailable in multiuser mode.
Single-user mode is unchanged. No persistent history or per-folder permissions are introduced.
