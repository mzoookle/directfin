"""Private, metadata-only reference adapter for Directfin's catalog v1 API."""
import functools
import json
import re
import threading
import unicodedata
from concurrent.futures import ThreadPoolExecutor, wait
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlsplit

VIDEO_ID = re.compile(r"[A-Za-z0-9_-]{11}\Z")
MAX_RESULTS = 30
MAX_RELEASES = 100
MAX_TRACKS = 100
RADIO_LOOKUPS = 8
RADIO_ENRICH_SECONDS = 3
# Bound outstanding work across all simultaneous radio requests. Each worker
# creates its own HTTP session; never share a YTMusic instance between threads.
RADIO_POOL = ThreadPoolExecutor(max_workers=RADIO_LOOKUPS, thread_name_prefix="radio-catalog")
RADIO_SLOTS = threading.BoundedSemaphore(RADIO_LOOKUPS)
ARTIST_ID = re.compile(r"UC[A-Za-z0-9_-]{22}\Z")
ALBUM_ID = re.compile(r"MPREb_[A-Za-z0-9_-]{1,100}\Z")


def text(value):
    if not isinstance(value, str):
        return ""
    value = value.strip()
    return value if len(value.encode("utf-8")) <= 1000 else ""


def valid_id(value, pattern):
    return isinstance(value, str) and pattern.fullmatch(value) is not None


ARTWORK_HOSTS = {"lh3.googleusercontent.com", "lh4.googleusercontent.com", "lh5.googleusercontent.com", "lh6.googleusercontent.com", "yt3.ggpht.com", "yt3.googleusercontent.com"}


def artwork(row):
    """Return the best supported HTTPS thumbnail, never an arbitrary URL."""
    thumbs = row.get("thumbnails") or row.get("thumbnail") or []
    if isinstance(thumbs, dict):
        thumbs = thumbs.get("thumbnails") or []
    if not isinstance(thumbs, list):
        return ""
    candidates = []
    for thumb in thumbs[:50]:
        if not isinstance(thumb, dict):
            continue
        raw = thumb.get("url")
        if not isinstance(raw, str) or not 0 < len(raw) <= 2048 or any(ord(c) <= 32 or ord(c) == 127 for c in raw):
            continue
        try:
            u = urlsplit(raw)
            if u.scheme != "https" or u.hostname not in ARTWORK_HOSTS or u.port not in (None, 443) or u.username is not None or u.password is not None or u.fragment or not u.path or "\\" in raw:
                continue
        except ValueError:
            continue
        width, height = number(thumb.get("width"), 8192), number(thumb.get("height"), 8192)
        # Prefer the smallest image at least 400px, otherwise the largest available.
        size = min(width, height)
        candidates.append(((size >= 400, -size if size >= 400 else size), raw))
    return max(candidates, default=((False, 0), ""))[1]


def add_artwork(target, row):
    image = artwork(row)
    if image:
        target["artworkUrl"] = image
    return target


def artist_fields(row):
    artists = row.get("artists")
    if not isinstance(artists, list):
        return text(row.get("artist")), ""
    names = [text(a.get("name")) for a in artists if isinstance(a, dict)]
    artist_id = artists[0].get("id") if len(artists) == 1 and isinstance(artists[0], dict) else None
    return text(", ".join(filter(None, names))), artist_id if valid_id(artist_id, ARTIST_ID) else ""


def normalize(results, limit):
    songs = []
    seen = set()
    for row in results:
        if not isinstance(row, dict) or row.get("resultType") != "song" or row.get("isAvailable") is False:
            continue
        video_id = row.get("videoId")
        title = text(row.get("title"))
        artist, artist_id = artist_fields(row)
        album = row.get("album")
        album_id = album.get("id") if isinstance(album, dict) else None
        album = text(album.get("name")) if isinstance(album, dict) else text(album)
        duration = row.get("duration_seconds")
        if isinstance(duration, str) and duration.isascii() and duration.isdigit() and len(duration) <= 4:
            duration = int(duration)
        if (not isinstance(video_id, str) or not VIDEO_ID.fullmatch(video_id) or video_id in seen
                or not title or not artist or type(duration) is not int or not 1 <= duration <= 3600):
            continue
        seen.add(video_id)
        song = {"videoId": video_id, "title": title, "artist": artist, "album": album, "durationSeconds": duration}
        if artist_id:
            song["artistId"] = artist_id
        if valid_id(album_id, ALBUM_ID):
            song["albumId"] = album_id
        songs.append(add_artwork(song, row))
        if len(songs) >= limit:
            break
    return songs


def with_music(callback):
    import requests
    from ytmusicapi import YTMusic
    with requests.Session() as session:
        session.request = functools.partial(session.request, timeout=3)
        return callback(YTMusic(requests_session=session))


def fetch_songs(query, limit):
    return with_music(lambda music: normalize(music.search(query, filter="songs", limit=limit), limit))


def number(value, maximum):
    if isinstance(value, str) and value.isascii() and value.isdigit() and len(value) <= 4:
        value = int(value)
    return value if type(value) is int and 0 < value <= maximum else 0


def normalize_artists(rows, limit):
    result, seen = [], set()
    for row in rows:
        if not isinstance(row, dict):
            continue
        ident, name = row.get("browseId"), text(row.get("artist") or row.get("name"))
        if valid_id(ident, ARTIST_ID) and name and ident not in seen:
            seen.add(ident)
            result.append(add_artwork({"id": ident, "name": name}, row))
            if len(result) == limit:
                break
    return result


def normalize_albums(rows, limit, fallback_artist="", fallback_id=""):
    result, seen = [], set()
    for row in rows:
        if not isinstance(row, dict):
            continue
        ident, title = row.get("browseId"), text(row.get("title"))
        artist, artist_id = artist_fields(row)
        artist = artist or fallback_artist
        artist_id = artist_id or (fallback_id if artist == fallback_artist else "")
        if valid_id(ident, ALBUM_ID) and title and artist and ident not in seen:
            seen.add(ident)
            result.append(add_artwork({"id": ident, "title": title, "artist": artist, "artistId": artist_id,
                           "year": number(row.get("year"), 9999), "trackCount": number(row.get("trackCount"), 10000)}, row))
            if len(result) == limit:
                break
    return result


def fetch_discovery(query, limit, kind):
    def discover(music):
        rows = music.search(query, filter=kind, limit=limit)
        return normalize_artists(rows, limit) if kind == "artists" else normalize_albums(rows, limit)
    return with_music(discover)


def artist_page(music, ident):
    data = music.get_artist(ident)
    name = text(data.get("name"))
    if not name:
        raise ValueError("artist missing")
    rows = []
    for kind in ("albums", "singles"):
        section = data.get(kind) or {}
        preview = section.get("results") or []
        rows.extend(preview)
        browse_id, params = section.get("browseId"), section.get("params")
        if valid_id(browse_id, ARTIST_ID) and isinstance(params, str) and 0 < len(params) <= 4096:
            try:
                rows.extend(music.get_artist_albums(browse_id, params, limit=50))
            except Exception:
                # Keep the top releases when expansion fails.
                pass
    return {"artist": add_artwork({"id": ident, "name": name}, data), "albums": normalize_albums(rows, MAX_RELEASES, name, ident)}


def album_page(music, ident):
    data = music.get_album(ident)
    header = normalize_albums([{**data, "browseId": ident}], 1)
    if not header:
        raise ValueError("album missing")
    album = header[0]
    # Videre opens public album playlists, not YouTube Music browse IDs.
    playlist = data.get("audioPlaylistId")
    if isinstance(playlist, str) and re.fullmatch(r"OLAK5uy_[A-Za-z0-9_-]{1,120}", playlist):
        album["playlistId"] = playlist
    songs = []
    # Album responses do not have resultType; preserve original positions,
    # including gaps for unavailable tracks. Repeated songs are legitimate.
    for index, row in enumerate((data.get("tracks") or [])[:MAX_TRACKS], 1):
        if not isinstance(row, dict):
            continue
        song = normalize([{**row, "resultType": "song", "album": {"name": album["title"], "id": ident},
                           "artists": row.get("artists") or data.get("artists")}], 1)
        if song:
            if album.get("artworkUrl"):
                song[0]["artworkUrl"] = album["artworkUrl"]
            song[0]["trackNumber"] = index
            songs.append(song[0])
    return {"album": album, "songs": songs}


def fetch_artist(ident):
    return with_music(lambda music: artist_page(music, ident))


def fetch_album(ident):
    return with_music(lambda music: album_page(music, ident))


def radio_duration(row):
    duration = number(row.get("duration_seconds"), 3600)
    if duration:
        return duration
    raw = row.get("length") or row.get("duration")
    if not isinstance(raw, str) or not re.fullmatch(r"[0-9]{1,2}:[0-9]{2}(?::[0-9]{2})?", raw):
        return 0
    parts = [int(v) for v in raw.split(":")]
    if any(v >= 60 for v in parts[1:]):
        return 0
    total = 0
    for part in parts:
        total = total * 60 + part
    return total if 1 <= total <= 3600 else 0


# Only strip presentation labels, never recording/version descriptors such as
# live, acoustic, remastered, cover, remix or featured artists.
PRESENTATION = re.compile(
    r"\s*(?:\((?:official(?: hd| 4k)? (?:music video|video|audio)|audio|music video)\)"
    r"|\[(?:official(?: hd| 4k)? (?:music video|video|audio)|audio|music video)\])\s*$", re.I)


def recording_text(value):
    return " ".join(unicodedata.normalize("NFKC", value).casefold().split())


def recording_title(title, artist):
    title = PRESENTATION.sub("", title).strip()
    for separator in (" - ", " – ", " — "):
        prefix, found, remainder = title.partition(separator)
        if found and recording_text(prefix) == recording_text(artist):
            title = remainder.strip()
            break
    return title


def radio_match(original, rows, counterpart_id="", seed=""):
    """Accept only a unique, album-backed recording with matching metadata."""
    if not isinstance(rows, list):
        return None
    title = recording_text(recording_title(original["title"], original["artist"]))
    artist = recording_text(original["artist"])
    candidates = {}
    for row in rows[:30]:
        if not isinstance(row, dict) or row.get("videoType") not in (None, "", "MUSIC_VIDEO_TYPE_ATV"):
            continue
        normalized = normalize([row], 1)
        if not normalized:
            continue
        song = normalized[0]
        if (song["videoId"] == seed or not song.get("album") or not song.get("albumId")
                or recording_text(recording_title(song["title"], song["artist"])) != title
                or recording_text(song["artist"]) != artist
                or abs(song["durationSeconds"] - original["durationSeconds"]) > 3):
            continue
        if original.get("artistId") and song.get("artistId") and original["artistId"] != song["artistId"]:
            continue
        if original.get("albumId") and original["albumId"] != song["albumId"]:
            continue
        if original.get("album") and recording_text(original["album"]) != recording_text(song["album"]):
            continue
        song["title"] = recording_title(song["title"], song["artist"])
        candidates[song["videoId"]] = song
    # A documented song/video counterpart or the original ID can disambiguate
    # identical search hits, but neither overrides the metadata checks above.
    for preferred in (counterpart_id, original["videoId"]):
        if preferred in candidates:
            return candidates[preferred]
    return next(iter(candidates.values())) if len(candidates) == 1 else None


def lookup_radio_recording(song, counterpart_id, seed):
    query = song["artist"] + " " + recording_title(song["title"], song["artist"])
    if len(query.encode("utf-8")) > 200:
        return None
    try:
        return with_music(lambda music: radio_match(song, music.search(query, filter="songs", limit=10), counterpart_id, seed))
    except Exception:
        return None


def enrich_radio(songs, row_by_id, seed):
    pending = {}
    for index, song in enumerate(songs):
        if len(pending) >= RADIO_LOOKUPS:
            break
        row = row_by_id[song["videoId"]]
        video_type = row.get("videoType")
        if (song.get("albumId") and song.get("artworkUrl")
                and video_type in (None, "", "MUSIC_VIDEO_TYPE_ATV")
                and recording_title(song["title"], song["artist"]) == song["title"]):
            continue
        if not RADIO_SLOTS.acquire(blocking=False):
            break
        counterpart = row.get("counterpart")
        counterpart_id = counterpart.get("videoId") if isinstance(counterpart, dict) else ""
        if not valid_id(counterpart_id, VIDEO_ID):
            counterpart_id = ""
        try:
            future = RADIO_POOL.submit(lookup_radio_recording, song, counterpart_id, seed)
        except BaseException:
            RADIO_SLOTS.release()
            raise
        future.add_done_callback(lambda _: RADIO_SLOTS.release())
        pending[future] = index
    refined = 0
    if pending:
        done, unfinished = wait(pending, timeout=RADIO_ENRICH_SECONDS)
        for future in unfinished:
            future.cancel()
        for future in done:
            try:
                match = future.result()
                if match:
                    index = pending[future]
                    if match["videoId"] == songs[index]["videoId"] and not match.get("artworkUrl") and songs[index].get("artworkUrl"):
                        match["artworkUrl"] = songs[index]["artworkUrl"]
                    songs[index] = match
                    refined += 1
            except Exception:
                pass  # Return the original recommendation when enrichment fails.
    result, seen = [], {seed}
    for song in songs:
        if song["videoId"] not in seen:
            result.append(song)
            seen.add(song["videoId"])
    print(f"catalog radio enrichment attempted={len(pending)} refined={refined} returned={len(result)}", flush=True)
    return result


def radio_page(music, ident, limit):
    data = music.get_watch_playlist(videoId=ident, radio=True, limit=limit + 1)
    tracks = data.get("tracks") or []
    if not isinstance(tracks, list):
        raise ValueError("invalid radio")
    rows = []
    for row in tracks[:200]:
        if (not isinstance(row, dict) or row.get("videoId") == ident
                or "PODCAST" in str(row.get("videoType", "")).upper()
                or row.get("isAvailable") is False):
            continue
        rows.append({**row, "resultType": "song", "duration_seconds": radio_duration(row)})
    songs = normalize(rows, limit)
    row_by_id = {}
    for row in rows:
        if valid_id(row.get("videoId"), VIDEO_ID):
            row_by_id.setdefault(row["videoId"], row)
    return enrich_radio(songs, row_by_id, ident)



def lyrics_page(music, ident):
    empty = {"synced": False, "lines": []}
    watch = music.get_watch_playlist(videoId=ident, limit=1)
    browse = watch.get("lyrics")
    if not isinstance(browse, str) or not re.fullmatch(r"MPLYt[A-Za-z0-9_-]{1,512}", browse):
        return empty
    try:
        data = music.get_lyrics(browse, timestamps=True)
    except Exception:
        data = music.get_lyrics(browse, timestamps=False)
    if not data:
        return empty
    raw = data.get("lyrics")
    synced = data.get("hasTimestamps") is True
    if synced and isinstance(raw, list):
        lines = []
        for row in raw:
            value = row.get("text") if isinstance(row, dict) else getattr(row, "text", None)
            start = row.get("start_time") if isinstance(row, dict) else getattr(row, "start_time", None)
            if isinstance(start, str) and start.isascii() and start.isdigit() and len(start) <= 8:
                start = int(start)
            if not isinstance(value, str) or type(start) is not int or not 0 <= start <= 86400000:
                return empty
            lines.append({"start": start, "value": value})
        lines.sort(key=lambda line: line["start"])
    elif isinstance(raw, str):
        synced = False
        lines = [{"value": line} for line in raw.splitlines()]
    else:
        return empty
    if len(lines) > 2000 or sum(len(line["value"].encode("utf-8")) for line in lines) > 131072:
        return empty
    return {"synced": synced, "lines": lines, "source": text(data.get("source")) or "YouTube Music"}


def fetch_lyrics(ident):
    return with_music(lambda music: lyrics_page(music, ident))

def fetch_radio(ident, limit):
    return with_music(lambda music: radio_page(music, ident, limit))


class Handler(BaseHTTPRequestHandler):
    def setup(self):
        self.request.settimeout(10)
        super().setup()

    def log_message(self, *_):
        # The default access logger includes query strings.
        pass

    def reply(self, status, payload):
        data = json.dumps(payload, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Cache-Control", "no-store")
        self.send_header("X-Content-Type-Options", "nosniff")
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        try:
            target = urlsplit(self.path)
            if target.path == "/healthz" and not target.query:
                self.reply(200, {"status": "ok"})
                return
            if target.netloc or target.fragment or target.path not in ("/v1/search", "/v1/artists", "/v1/albums", "/v1/artist", "/v1/album", "/v1/radio", "/v1/lyrics"):
                self.reply(404, {"error": "not_found"})
                return
            params = parse_qs(target.query, keep_blank_values=True, max_num_fields=2)
            if any(len(v) != 1 for v in params.values()):
                raise ValueError("parameters")
            if target.path == "/v1/radio":
                if set(params) != {"id", "limit"}:
                    raise ValueError("parameters")
                ident = params["id"][0]
                raw_limit = params["limit"][0]
                if not valid_id(ident, VIDEO_ID) or not re.fullmatch(r"[0-9]{1,2}", raw_limit):
                    raise ValueError("radio parameters")
                limit = int(raw_limit)
                if not 1 <= limit <= MAX_RESULTS:
                    raise ValueError("limit")
            elif target.path in ("/v1/artist", "/v1/album", "/v1/lyrics"):
                if set(params) != {"id"}:
                    raise ValueError("parameters")
                ident = params["id"][0]
                if not valid_id(ident, ARTIST_ID if target.path == "/v1/artist" else VIDEO_ID if target.path == "/v1/lyrics" else ALBUM_ID):
                    raise ValueError("id")
            else:
                if set(params) != {"q", "limit"}:
                    raise ValueError("parameters")
                query = params["q"][0].strip()
                raw_limit = params["limit"][0]
                if not raw_limit.isascii() or not raw_limit.isdigit() or len(raw_limit) > 2:
                    raise ValueError("limit")
                limit = int(raw_limit)
                if not query or len(query.encode("utf-8")) > 200 or not 1 <= limit <= MAX_RESULTS:
                    raise ValueError("query")
        except (ValueError, UnicodeError):
            self.reply(400, {"error": "invalid_parameters"})
            return
        try:
            if target.path == "/v1/radio":
                payload = {"songs": fetch_radio(ident, limit)}
            elif target.path == "/v1/lyrics":
                payload = fetch_lyrics(ident)
            elif target.path == "/v1/search":
                payload = {"songs": fetch_songs(query, limit)}
            elif target.path in ("/v1/artists", "/v1/albums"):
                kind = target.path.rsplit("/", 1)[1]
                payload = {kind: fetch_discovery(query, limit, kind)}
            elif target.path == "/v1/artist":
                payload = fetch_artist(ident)
            else:
                payload = fetch_album(ident)
        except Exception:
            print("catalog upstream failure", flush=True)
            self.reply(502, {"error": "upstream_failure"})
            return
        self.reply(200, payload)


class Server(ThreadingHTTPServer):
    daemon_threads = True
    request_queue_size = 16

    def __init__(self, address, handler):
        self.slots = threading.BoundedSemaphore(8)
        super().__init__(address, handler)

    def process_request(self, request, address):
        if not self.slots.acquire(blocking=False):
            try:
                request.settimeout(1)
                request.sendall(b"HTTP/1.1 503 Service Unavailable\r\nConnection: close\r\nContent-Length: 0\r\n\r\n")
            except OSError:
                pass
            finally:
                self.shutdown_request(request)
            return
        try:
            super().process_request(request, address)
        except BaseException:
            self.slots.release()
            raise

    def process_request_thread(self, request, address):
        try:
            super().process_request_thread(request, address)
        finally:
            self.slots.release()

    def handle_error(self, request, address):
        print("catalog request failed", flush=True)


if __name__ == "__main__":
    print("catalog listening on port 8080 (private network only)", flush=True)
    with Server(("0.0.0.0", 8080), Handler) as server:
        server.serve_forever()
