package invidious

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTranscriptCaptionFallback(t *testing.T) {
	for _, tc := range []struct {
		name                        string
		status, captionStatus, want int
		mime, content, query        string
		calls                       int
	}{
		{"fallback", 500, 200, 200, "text/vtt; charset=utf-8", "WEBVTT\r\nLanguage: en\r\n\r\n1\r\n00:01.250 --> 00:03.000 align:start\r\nHello &amp; world\r\nsecond line\r\n\r\n00:03.000 --> 00:04.000\r\nAgain\r\n", "?label=English+%28auto-generated%29", 2},
		{"native", 200, 200, 200, "text/vtt", "", "?label=English", 1},
		{"empty", 500, 200, 502, "text/vtt", "WEBVTT\n\n", "?label=English", 3},
		{"html", 500, 200, 502, "text/html", "<html>login</html>", "?label=English", 2},
		{"redirect", 500, 302, 502, "text/vtt", "", "?label=English", 2},
		{"caption forbidden", 500, 403, 502, "text/vtt", "", "?label=English", 2},
		{"upstream forbidden", 403, 200, 502, "text/vtt", "", "?label=English", 1},
		{"rate limited", 429, 200, 429, "text/vtt", "", "?label=English", 1},
		{"listing", 500, 200, 502, "text/vtt", "", "", 1},
		{"duplicate", 500, 200, 502, "text/vtt", "", "?label=English&label=French", 1},
		{"retry after", 503, 200, 502, "text/vtt", "", "?label=English", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Header.Get(KeyHeader) != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Error("credentials forwarded")
				}
				if r.URL.Path == "/api/v1/transcripts/"+videoID {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tc.status)
					fmt.Fprint(w, `{"transcript":{"body":[]}}`)
					return
				}
				if tc.name == "empty" && r.URL.Path == "/watch" {
					http.NotFound(w, r)
					return
				}
				if r.URL.Path != "/api/v1/captions/"+videoID || "?"+r.URL.RawQuery != tc.query {
					t.Error("unexpected fallback target")
					w.WriteHeader(400)
					return
				}
				w.Header().Set("Content-Type", tc.mime)
				w.Header().Set("Location", "/login")
				w.WriteHeader(tc.captionStatus)
				fmt.Fprint(w, tc.content)
			}))
			defer up.Close()
			a, err := New(Config{Upstream: up.URL, Key: testKey})
			if err != nil {
				t.Fatal(err)
			}
			w := previewRequest(a, "GET", "/api/v1/transcripts/"+videoID+tc.query, testKey, "")
			if w.Code != tc.want || calls != tc.calls {
				t.Fatalf("status %d calls %d body %s", w.Code, calls, w.Body.String())
			}
			if tc.name == "fallback" {
				var got struct {
					Transcript struct {
						Label, LanguageCode string
						Body                []transcriptCue
					}
				}
				if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Transcript.Label != "English (auto-generated)" || got.Transcript.LanguageCode != "en" || len(got.Transcript.Body) != 2 || got.Transcript.Body[0].Start != 1250 || got.Transcript.Body[0].End != 3000 || got.Transcript.Body[0].Line != "Hello &amp; world second line" {
					t.Fatal(w.Body.String())
				}
			}
		})
	}
}

func TestTranscriptFromVTT(t *testing.T) {
	for _, s := range []string{"", "<html>login</html>", "WEBVTT\n\nNOTE hi\n00:00.000 --> 00:01.000\nNo\n", "WEBVTT\n\n00:60.000 --> 00:61.000\nBad\n", "WEBVTT\n\n00:02.000 --> 00:01.000\nBad\n", strings.Repeat("x", maxBody+1)} {
		if transcriptFromVTT([]byte(s), "English") != nil {
			t.Error("invalid VTT accepted")
		}
	}
}
