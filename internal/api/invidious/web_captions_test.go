package invidious

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWebCaptionsProxy(t *testing.T) {
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get(KeyHeader) != "" {
			t.Error("credentials forwarded")
		}
		switch r.URL.Path {
		case "/api/v1/captions/abcdefghijk":
			switch r.URL.Query().Get("label") {
			case "":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"captions":[{"label":"English","languageCode":"en","url":"https://private.invalid/caption"},{"label":"French & Canada","languageCode":"fr-CA"},{"label":"English","languageCode":"en"},{"label":"bad","languageCode":"../../bad"}]}`))
			case "English":
				w.Header().Set("Content-Type", "text/vtt")
				_, _ = w.Write([]byte("WEBVTT\n\nSTYLE\n::cue { color: red; }\n\n00:00:01.000 --> 00:00:03.000\n<b>Hello &amp; goodbye</b>\n"))
			case "French & Canada":
				w.Header().Set("Content-Type", "text/vtt")
				_, _ = w.Write([]byte("WEBVTT\n\n"))
			default:
				http.NotFound(w, r)
			}
		case "/watch":
			if r.URL.Query().Get("v") != "abcdefghijk" {
				t.Error("incorrect watch ID")
			}
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<video id="player"><track kind="captions" label="French &amp; Canada" src="/companion/api/v1/captions/abcdefghijk?label=French+%26+Canada&amp;check=private-signature"></video>`))
		case "/companion/api/v1/captions/abcdefghijk":
			if r.URL.Query().Get("check") != "private-signature" || r.URL.Query().Get("label") != "French & Canada" {
				t.Error("invalid companion query")
			}
			w.Header().Set("Content-Type", "text/vtt")
			_, _ = w.Write([]byte("WEBVTT\n\n00:00:02.000 --> 00:00:04.000\nBonjour\n"))
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	a, err := NewMultiuser(Config{Upstream: upstream.URL, AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32), PublicURL: "https://directfin.example"}, webBrowseAuth{})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	rows, status := a.WebCaptions(ctx, "abcdefghijk")
	if status != 200 || len(rows) != 2 || rows[1].LanguageCode != "fr-CA" {
		t.Fatalf("list %d %+v", status, rows)
	}
	raw, _ := json.Marshal(rows)
	if strings.Contains(string(raw), "private.invalid") {
		t.Fatal("upstream URL disclosed")
	}
	for _, test := range []struct{ label, want string }{{"English", "Hello &amp; goodbye"}, {"French & Canada", "Bonjour"}} {
		body, status := a.WebCaptionVTT(ctx, "abcdefghijk", test.label)
		if status != 200 || !strings.Contains(string(body), test.want) || strings.Contains(string(body), "private-signature") || strings.Contains(string(body), "STYLE") || strings.Contains(string(body), "<b>") {
			t.Fatalf("track %d %q", status, body)
		}
	}
	before := requests.Load()
	for _, id := range []string{"../private", "df12345678B"} {
		if _, status := a.WebCaptions(ctx, id); status != 400 {
			t.Fatal(status)
		}
	}
	if _, status := a.WebCaptionVTT(ctx, "abcdefghijk", "invalid\nlabel"); status != 400 {
		t.Fatal(status)
	}
	if requests.Load() != before {
		t.Fatal("invalid request reached upstream")
	}
	if _, status := a.WebCaptionVTT(ctx, "abcdefghijk", "missing"); status != 502 {
		t.Fatal(status)
	}
}

func TestWebPlainVTTSafeCues(t *testing.T) {
	for _, input := range []string{"", "<html>bad</html>", "WEBVTT\n\n", "WEBVTT\n\n00:00:03.000 --> 00:00:01.000\nbad"} {
		if webPlainVTT([]byte(input), "English") != nil {
			t.Fatalf("accepted %q", input)
		}
	}
	got := string(webPlainVTT([]byte("WEBVTT\n\n01:02:03.004 --> 01:02:05.006\n&lt;script&gt; it's fine\n"), "English"))
	if !strings.Contains(got, "01:02:03.004 --> 01:02:05.006") || !strings.Contains(got, "&lt;script&gt; it's fine") || strings.Contains(got, "<script>") {
		t.Fatal(got)
	}
}
