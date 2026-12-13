import json
import threading
import unittest
import urllib.error
import urllib.request
from unittest.mock import patch

import app


class CatalogTests(unittest.TestCase):
    def test_lyrics(self):
        from unittest.mock import Mock
        from types import SimpleNamespace
        music = Mock()
        music.get_watch_playlist.return_value = {"lyrics": "MPLYt_example"}
        music.get_lyrics.return_value = {"lyrics": [SimpleNamespace(text="Second", start_time=2000), SimpleNamespace(text="First", start_time=0)], "hasTimestamps": True}
        self.assertEqual(app.lyrics_page(music, "abcdefghijk")["lines"], [{"start": 0, "value": "First"}, {"start": 2000, "value": "Second"}])
        music.get_lyrics.side_effect = [RuntimeError(), {"lyrics": "Example\nAnother", "hasTimestamps": False}]
        self.assertEqual(app.lyrics_page(music, "abcdefghijk")["lines"], [{"value": "Example"}, {"value": "Another"}])
        music.get_watch_playlist.return_value = {"lyrics": "../invalid"}
        self.assertEqual(app.lyrics_page(music, "abcdefghijk")["lines"], [])

    def test_normalize(self):
        row = {"resultType": "song", "videoId": "abcdefghijk", "title": "Song", "artists": [{"name": "Artist"}], "album": {"name": "Album"}, "duration_seconds": 120, "thumbnails": [{"url": "https://example.invalid"}]}
        expected = {"videoId": "abcdefghijk", "title": "Song", "artist": "Artist", "album": "Album", "durationSeconds": 120}
        self.assertEqual(app.normalize([row, row, {**row, "videoId": "bad"}, {**row, "videoId": "abcdefghij2", "isAvailable": False}, {**row, "videoId": "abcdefghij3", "resultType": "video"}], 30), [expected])

    def test_browse_shapes(self):
        artist_id = "UCabcdefghijklmnopqrstuv"
        album_id = "MPREb_example123"
        from unittest.mock import Mock
        music = Mock()
        music.get_artist.return_value = {"name": "Artist", "albums": {"results": [{"browseId": album_id, "title": "Album", "year": "2001"}], "browseId": artist_id, "params": "abc"}}
        music.get_artist_albums.return_value = [{"browseId": "MPREb_more123", "title": "More"}]
        result = app.artist_page(music, artist_id)
        self.assertEqual(result["artist"], {"id": artist_id, "name": "Artist"})
        self.assertEqual([a["id"] for a in result["albums"]], [album_id, "MPREb_more123"])
        music.get_artist_albums.assert_called_once_with(artist_id, "abc", limit=50)
        music.get_album.return_value = {"title": "Album", "artists": [{"name": "Artist", "id": artist_id}], "tracks": [
            {"videoId": "abcdefghijk", "title": "First", "duration_seconds": 100},
            {"videoId": "abcdefghij2", "title": "Unavailable", "duration_seconds": 100, "isAvailable": False},
            {"videoId": "abcdefghij3", "title": "Third", "duration_seconds": 100}]}
        result = app.album_page(music, album_id)
        self.assertEqual([s["trackNumber"] for s in result["songs"]], [1, 3])
        self.assertEqual(result["songs"][0]["albumId"], album_id)
        self.assertEqual(result["songs"][0]["artistId"], artist_id)
        self.assertNotIn("playlistId", result["album"])
        music.get_album.return_value["audioPlaylistId"] = "OLAK5uy_release123"
        self.assertEqual(app.album_page(music, album_id)["album"]["playlistId"], "OLAK5uy_release123")
        for invalid in ("MPREb_wrong", "PLwrong", "OLAK5uy_/wrong", None):
            music.get_album.return_value["audioPlaylistId"] = invalid
            self.assertNotIn("playlistId", app.album_page(music, album_id)["album"])
        self.assertEqual(app.normalize_artists([{"browseId": artist_id, "artist": "Artist"}, {"browseId": "../bad", "artist": "Bad"}], 30), [{"id": artist_id, "name": "Artist"}])

    def test_artwork(self):
        small = {"url": "https://lh3.googleusercontent.com/small", "width": 120, "height": 120}
        medium = {"url": "https://lh3.googleusercontent.com/medium", "width": 544, "height": 544}
        large = {"url": "https://lh3.googleusercontent.com/large", "width": 1080, "height": 1080}
        bad = {"url": "https://lh3.googleusercontent.com.evil.test/image", "width": 400, "height": 400}
        self.assertEqual(app.artwork({"thumbnails": [small, medium, large, bad]}), medium["url"])
        self.assertEqual(app.artwork({"thumbnails": [bad]}), "")
        self.assertEqual(app.artwork({"thumbnail": {"thumbnails": [small]}}), small["url"])
        artist = app.normalize_artists([{"browseId": "UCabcdefghijklmnopqrstuv", "artist": "Artist", "thumbnails": [medium]}], 1)[0]
        self.assertEqual(artist["artworkUrl"], medium["url"])
        album = app.normalize_albums([{"browseId": "MPREb_example123", "title": "Album", "artist": "Artist", "thumbnails": [medium]}], 1)[0]
        self.assertEqual(album["artworkUrl"], medium["url"])

    def test_radio(self):
        from unittest.mock import Mock
        music = Mock()
        seed = "abcdefghijk"
        row = {"videoId": "abcdefghij2", "title": "Related", "artists": [{"name": "Artist"}],
               "album": {"name": "Album", "id": "MPREb_example123"}, "length": "3:07",
               "thumbnail": [{"url": "https://lh3.googleusercontent.com/art", "width": 400, "height": 400}]}
        music.get_watch_playlist.return_value = {"tracks": [{**row, "videoId": seed}, row, row,
            {**row, "videoId": "abcdefghij3", "length": "0:99"},
            {**row, "videoId": "abcdefghij4", "isAvailable": False},
            {**row, "videoId": "abcdefghij5", "videoType": "MUSIC_VIDEO_TYPE_PODCAST_EPISODE"},
            {**row, "videoId": "abcdefghij6", "title": "Next", "duration_seconds": 120}]}
        result = app.radio_page(music, seed, 3)
        music.get_watch_playlist.assert_called_once_with(videoId=seed, radio=True, limit=4)
        self.assertEqual([s["videoId"] for s in result], ["abcdefghij2", "abcdefghij6"])
        self.assertEqual(result[0]["durationSeconds"], 187)
        self.assertEqual(result[0]["artworkUrl"], row["thumbnail"][0]["url"])

    def test_radio_refinement(self):
        from unittest.mock import Mock
        music = Mock()
        seed = "abcdefghijk"
        original = {"videoId": "abcdefghij2", "title": "Artist - Song (Official HD Video)",
                    "artists": [{"name": "Artist"}], "length": "3:07", "videoType": "MUSIC_VIDEO_TYPE_OMV",
                    "counterpart": {"videoId": "abcdefghij3"}}
        candidate = {"videoId": "abcdefghij3", "title": "Song", "artists": [{"name": "Artist"}],
                     "album": {"name": "Album", "id": "MPREb_example123"}, "duration_seconds": 186,
                     "resultType": "song", "videoType": "MUSIC_VIDEO_TYPE_ATV",
                     "thumbnails": [{"url": "https://lh3.googleusercontent.com/cover", "width": 544, "height": 544}]}
        next_row = {**candidate, "videoId": "abcdefghij4", "title": "Next"}
        music.get_watch_playlist.return_value = {"tracks": [original, next_row, original]}
        music.search.return_value = [candidate, {**candidate, "videoId": "abcdefghij5"}]
        with patch.object(app, "with_music", side_effect=lambda callback: callback(music)):
            result = app.radio_page(music, seed, 3)
        self.assertEqual([s["videoId"] for s in result], ["abcdefghij3", "abcdefghij4"])
        self.assertEqual(result[0]["title"], "Song")
        self.assertEqual(result[0]["album"], "Album")
        self.assertEqual(result[0]["artworkUrl"], candidate["thumbnails"][0]["url"])
        music.search.assert_called_once_with("Artist Song", filter="songs", limit=10)
        raw = app.normalize([{**original, "resultType": "song", "duration_seconds": 187}], 1)[0]
        self.assertIsNone(app.radio_match(raw, [candidate, {**candidate, "videoId": "abcdefghij5"}]))
        for change in ({"title": "Song (Live)"}, {"duration_seconds": 200}, {"artists": [{"name": "Other"}]},
                       {"videoType": "MUSIC_VIDEO_TYPE_OMV"}, {"album": None}):
            self.assertIsNone(app.radio_match(raw, [{**candidate, **change}]))
        with patch.object(app, "with_music", side_effect=RuntimeError("unavailable")):
            result = app.radio_page(music, seed, 3)
        self.assertEqual(result[0]["videoId"], original["videoId"])

    def test_radio_lookup_cap_and_seed_exclusion(self):
        from unittest.mock import Mock
        music = Mock()
        seed = "abcdefghijk"
        rows = [{"videoId": f"track{i:06d}", "title": f"Song {i}", "artists": [{"name": "Artist"}],
                 "length": "3:07", "videoType": "MUSIC_VIDEO_TYPE_OMV"} for i in range(12)]
        music.get_watch_playlist.return_value = {"tracks": rows}
        with patch.object(app, "lookup_radio_recording", return_value=None) as lookup:
            result = app.radio_page(music, seed, 30)
        self.assertEqual(len(result), 12)
        self.assertEqual(lookup.call_count, app.RADIO_LOOKUPS)
        self.assertEqual([s["videoId"] for s in result], [r["videoId"] for r in rows])
        raw = result[0]
        candidate = {"videoId": seed, "title": raw["title"], "artists": [{"name": "Artist"}],
                     "duration_seconds": 187, "resultType": "song", "album": {"name": "Album", "id": "MPREb_example123"}}
        self.assertIsNone(app.radio_match(raw, [candidate], seed=seed))

    def test_radio_enrichment_deadline(self):
        started = threading.Event()
        release = threading.Event()
        finished = threading.Event()
        song = {"videoId": "abcdefghij2", "title": "Song", "artist": "Artist", "durationSeconds": 120}

        def slow(*args):
            started.set()
            try:
                release.wait(2)
                return {**song, "title": "Late result"}
            finally:
                finished.set()

        try:
            with patch.object(app, "lookup_radio_recording", side_effect=slow), patch.object(app, "RADIO_ENRICH_SECONDS", 0.05):
                result = app.enrich_radio([song], {song["videoId"]: {}}, "abcdefghijk")
            self.assertTrue(started.is_set())
            self.assertFalse(finished.is_set())
            self.assertEqual(result, [song])
        finally:
            release.set()
            finished.wait(2)

    def test_http_contract(self):
        server = app.Server(("127.0.0.1", 0), app.Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        self.addCleanup(server.server_close)
        self.addCleanup(thread.join, 2)
        self.addCleanup(server.shutdown)
        base = f"http://127.0.0.1:{server.server_port}"
        with patch.object(app, "fetch_songs", return_value=[{"videoId": "abcdefghijk"}]) as fetch:
            with urllib.request.urlopen(base + "/v1/search?q=Artist%20%26%20song&limit=30") as response:
                self.assertEqual(json.load(response), {"songs": [{"videoId": "abcdefghijk"}]})
            fetch.assert_called_once_with("Artist & song", 30)
            for path, status in [("/v1/search?q=foo&limit=31", 400), ("/v1/search?limit=1", 400), ("/other", 404)]:
                with self.assertRaises(urllib.error.HTTPError) as error:
                    urllib.request.urlopen(base + path)
                self.assertEqual(error.exception.code, status)
            fetch.assert_called_once()
        with patch.object(app, "fetch_discovery", return_value=[{"id": "MPREb_example123"}]) as fetch:
            with urllib.request.urlopen(base + "/v1/albums?q=Artist&limit=30") as response:
                self.assertEqual(json.load(response), {"albums": [{"id": "MPREb_example123"}]})
            fetch.assert_called_once_with("Artist", 30, "albums")
        with patch.object(app, "fetch_album", return_value={"songs": []}) as fetch:
            with urllib.request.urlopen(base + "/v1/album?id=MPREb_example123") as response:
                self.assertEqual(json.load(response), {"songs": []})
            with self.assertRaises(urllib.error.HTTPError) as error:
                urllib.request.urlopen(base + "/v1/album?id=../../bad")
            self.assertEqual(error.exception.code, 400)
            fetch.assert_called_once_with("MPREb_example123")
        with patch.object(app, "fetch_radio", return_value=[{"videoId": "abcdefghij2"}]) as fetch:
            with urllib.request.urlopen(base + "/v1/radio?id=abcdefghijk&limit=20") as response:
                self.assertEqual(json.load(response), {"songs": [{"videoId": "abcdefghij2"}]})
            for path in ("/v1/radio?id=../../bad&limit=20", "/v1/radio?id=abcdefghijk&limit=31", "/v1/radio?id=abcdefghijk&limit=0", "/v1/radio?id=abcdefghijk"):
                with self.assertRaises(urllib.error.HTTPError) as error:
                    urllib.request.urlopen(base + path)
                self.assertEqual(error.exception.code, 400)
            fetch.assert_called_once_with("abcdefghijk", 20)
        with patch.object(app, "fetch_songs", side_effect=RuntimeError("private query")):
            with self.assertRaises(urllib.error.HTTPError) as error:
                urllib.request.urlopen(base + "/v1/search?q=foo&limit=1")
            self.assertEqual(error.exception.code, 502)
            self.assertNotIn(b"private query", error.exception.read())


if __name__ == "__main__":
    unittest.main()
