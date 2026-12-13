# YouTube Web Chromecast

Enable the existing Directfin Web Cast configuration and YouTube Web. No new
configuration, ports, database migrations, or receiver SDK are required. Use
Cast next to the watch-page actions, connect to a receiver, and select Cast this
file in the existing Directfin Cast controller.

This increment casts the same validated H.264/AAC progressive MP4 fallback as
browser playback (720p where available, otherwise 360p). DASH-only videos do not
show a Cast action. Adaptive Cast, subtitles on the receiver, SponsorBlock on
the receiver, receiver artwork, automatic history from receiver playback, and
playback position handoff are not included. The controller begins at the start.

The existing configured receiver origin and `/browse/cast-receiver/` route must
be reachable by the Cast device without an interactive SSO login. Do not expose
the private Invidious upstream or exempt ordinary `/browse/youtube/` routes.
The receiver request requires both a session-bound Cast grant and the exact
encrypted media token, including on range requests. The grant signature binds
the video ID and SHA-256 digest of that token; it cannot be reused for another
stream or another protocol. The live Web session, remote music permission and
Invidious remote-video permission are checked on issuance and redemption, and
again before sending upstream media. Expiry or revocation prevents subsequent
requests; an already-open stream is not forcibly disconnected. Treat receiver
URLs as secrets and avoid logging their query strings.
