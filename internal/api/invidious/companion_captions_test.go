package invidious

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCompanionCaptionRecovery(t *testing.T) {
	const alias = "https://upstream.example"
	const label = "English (auto-generated)"
	const query = "label=English+%28auto-generated%29"
	const signed = "signed%2Btoken%3D"
	const vtt = "WEBVTT\nLanguage: en\n\n00:01.250 --> 00:03.000\nHello\n"
	track := `<track kind="captions" src="` + alias + `/companion/api/v1/captions/` + videoID + `?label=English (auto-generated)&amp;check=` + signed + `" label="` + label + `">`
	for _, tc := range []struct {
		name, page, canonical, endpoint                             string
		transcriptStatus, watchStatus, companionStatus, want, calls int
	}{
		{"transcript", `<html><title>İ</title><script>"` + track + `"</script><video style="outline:none;width:100%;background-color:#000" id="player" class="on-video_player video-js" controls playsinline><source src="/latest_version?id=abcdefghijk&amp;itag=18" type='video/mp4; codecs="avc1"'>` + track + `</video></html>`, "WEBVTT\n\n", "transcripts", 500, 200, 200, 200, 4},
		{"caption", `<video id='player'>` + track + `</video>`, "", "captions", 500, 200, 200, 200, 3},
		{"valid canonical", "", vtt, "transcripts", 500, 200, 200, 200, 2},
		{"external", `<video id="player">` + strings.Replace(track, alias, "https://evil.example", 1) + `</video>`, "WEBVTT\n\n", "transcripts", 500, 200, 200, 502, 3},
		{"wrong video", `<video id="player">` + strings.Replace(track, videoID, "12345678901", 1) + `</video>`, "WEBVTT\n\n", "transcripts", 500, 200, 200, 502, 3},
		{"wrong label", `<video id="player">` + strings.Replace(track, `label="`+label+`"`, `label="French"`, 1) + `</video>`, "WEBVTT\n\n", "transcripts", 500, 200, 200, 502, 3},
		{"duplicate check", `<video id="player">` + strings.Replace(track, signed, signed+"&amp;check=second", 1) + `</video>`, "WEBVTT\n\n", "transcripts", 500, 200, 200, 502, 3},
		{"ambiguous", `<video id="player">` + track + strings.Replace(track, signed, "another", 1) + `</video>`, "WEBVTT\n\n", "transcripts", 500, 200, 200, 502, 3},
		{"comment", `<video id="player"><!--` + track + `--></video>`, "WEBVTT\n\n", "transcripts", 500, 200, 200, 502, 3},
		{"script", `<video id="player"><script>"` + track + `"</script></video>`, "WEBVTT\n\n", "transcripts", 500, 200, 200, 502, 3},
		{"outside player", `<video id="other">` + track + `</video>`, "WEBVTT\n\n", "transcripts", 500, 200, 200, 502, 3},
		{"watch login redirect", `<video id="player">` + track + `</video>`, "WEBVTT\n\n", "transcripts", 500, 302, 200, 502, 3},
		{"companion forbidden", `<video id="player">` + track + `</video>`, "WEBVTT\n\n", "transcripts", 500, 200, 403, 502, 4},
		{"companion redirect", `<video id="player">` + track + `</video>`, "WEBVTT\n\n", "transcripts", 500, 200, 302, 502, 4},
		{"transcript forbidden", `<video id="player">` + track + `</video>`, "WEBVTT\n\n", "transcripts", 403, 200, 200, 502, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Header.Get(KeyHeader) != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Error("credential leak")
				}
				switch r.URL.Path {
				case "/api/v1/transcripts/" + videoID:
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tc.transcriptStatus)
					fmt.Fprint(w, `{"error":"upstream failure"}`)
				case "/api/v1/captions/" + videoID:
					if r.URL.Query().Get("label") != label {
						t.Error("label changed")
					}
					w.Header().Set("Content-Type", "text/vtt")
					fmt.Fprint(w, tc.canonical)
				case "/watch":
					if r.URL.RawQuery != "v="+videoID {
						t.Error("unexpected watch query")
					}
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.Header().Set("Location", "/login")
					w.WriteHeader(tc.watchStatus)
					fmt.Fprint(w, tc.page)
				case "/companion/api/v1/captions/" + videoID:
					if r.URL.RawQuery != "label=English%20(auto-generated)&check="+signed || r.URL.Query().Get("label") != label {
						t.Error("signed query changed")
					}
					w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
					w.Header().Set("Location", "/login")
					w.WriteHeader(tc.companionStatus)
					fmt.Fprint(w, vtt)
				default:
					t.Error("unexpected route")
					http.NotFound(w, r)
				}
			}))
			defer up.Close()
			a, err := New(Config{Upstream: up.URL, Key: testKey, PublicURL: "https://directfin.example", UpstreamPublicURL: alias})
			if err != nil {
				t.Fatal(err)
			}
			w := previewRequest(a, "GET", "/api/v1/"+tc.endpoint+"/"+videoID+"?"+query, testKey, "")
			if w.Code != tc.want || int(calls.Load()) != tc.calls {
				t.Fatalf("status %d calls %d body %s", w.Code, calls.Load(), w.Body.String())
			}
			if strings.Contains(w.Body.String(), "signed") || strings.Contains(w.Body.String(), alias) || w.Header().Get("Location") != "" {
				t.Fatal("leaked upstream details")
			}
			if tc.want == 200 {
				if tc.endpoint == "captions" {
					if w.Body.String() != vtt {
						t.Fatal(w.Body.String())
					}
				} else {
					var got struct {
						Transcript struct{ Body []transcriptCue }
					}
					if json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.Transcript.Body) != 1 || got.Transcript.Body[0].Start != 1250 {
						t.Fatal(w.Body.String())
					}
				}
			}
			before := calls.Load()
			if w := previewRequest(a, "GET", "/watch?v="+videoID, testKey, ""); w.Code != 404 {
				t.Fatal(w.Code)
			}
			if w := previewRequest(a, "GET", "/api/v1/captions/"+videoID+"?"+query, "", ""); w.Code != 401 {
				t.Fatal(w.Code)
			}
			if calls.Load() != before {
				t.Fatal("denied request hit upstream")
			}
		})
	}
}
