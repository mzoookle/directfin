# YouTube Web — Phase 2a (progressive video)

Apply after Phase 1b. No new environment variables, ports, database migrations,
API keys, or Pomerium exceptions. Keep `DIRECTFIN_API_YOUTUBE_WEB=true` and the
existing multiuser Invidious playback configuration. Invidious must provide
local/proxied progressive MP4 format URLs (including its configured public alias
if applicable). The browser accesses only the Directfin Web origin.

Search, select Watch, then use the browser's native video controls. Progressive
H.264/AAC format 22 (720p) or 18 (360p) is required; quality is selected on the
server. Other formats, DASH, HLS/live, captions, history updates, SponsorBlock
and Cast are not included in this increment. No transcoding is performed.
If a stream is unavailable or its grant expires, reload the watch page. Browser
Back returns to the previous search. Playback currently does not update Videre
history or subscriptions.

The Web grant uses a separate AEAD domain and an immutable account ID, expires
after two hours, and is usable only with a currently authorized Web session.
The existing API grant and Videre authentication are unchanged. Each media
request, including HEAD and seeking, resolves current session permissions and
rechecks them after upstream headers, before disclosure. Existing open streams
are not forcibly interrupted on permission changes. The existing fixed-origin
media client, range handling and eight-slot admission budget are shared. No
upstream URLs or reusable keys are rendered or forwarded. Do not log full stream
query strings or add public auth bypasses. A video stream consumes a media slot
until its HTTP response closes.

Validate real playback and seeking with proxied formats, permission revocation,
account switching, upstream outage, and existing Videre playback. Run Go tests,
race detector, vet and build before deploying. Test more than one video: modern
videos may have only adaptive formats, which this increment intentionally rejects.
