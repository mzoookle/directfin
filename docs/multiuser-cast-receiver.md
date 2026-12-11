# Multiuser Chromecast (Phase 6c.2)

Opt in with `DIRECTFIN_API_WEB=true`, `DIRECTFIN_API_CAST=true`, and
`DIRECTFIN_CAST_MEDIA_BASE_URL=https://directfin.example.com` (replace with the
origin reachable from your receiver). Keep Plex and DLNA disabled in multiuser
mode. No schema change or extra services. Use a trusted HTTPS origin; HTTP is
supported by the receiver URL configuration for trusted development networks,
but carries the grant in cleartext and may not work on a receiver. The browser
sender needs a secure context (trusted HTTPS or localhost).

Open the Cast link for a permitted file in Directfin Web. The authenticated
controller issues a `dfcast1` grant only for the selected resource, not for
library listings. Receiver paths are `/browse/cast-receiver/<kind>/<id>` (plus
`/<source>` for video). They require exactly one `grant` query parameter. No
cookie is required or used at the receiver. All media requests independently
recheck the grant, current session, permission mask and selected resource.
Preflight OPTIONS is noncredentialed and returns no media. CORS is scoped to
the receiver endpoint. Ordinary browser media remains session authenticated.

For Pomerium or another auth proxy, allow unauthenticated forwarding of only
the receiver prefix to Directfin (GET, HEAD, OPTIONS); Directfin validates the
grant itself. Do not expose the controller or library without normal auth, and
do not log query strings. The URL is a bearer capability: anyone with it can
redeem the specified resource while valid. A cookie from another user neither
extends nor revokes the capability. Do not share the URL. Two-hour grant TTL
and browser-session expiration apply; reopen the controller for fresh grants.
Logging out or changing permissions revokes future receiver requests, not
already-open streams. No remote downloads or transcoding. Cast compatibility
and codec support require real receiver testing. Legacy single-user Cast URLs
and copy controls are unchanged; multiuser listing pages deliberately do not
include copyable receiver URLs.
