package web

import (
	"bytes"
	"directfin/internal/api/invidious"
	"directfin/internal/invidiousaccount"
	"strings"
	"testing"
)

func TestYoutubeSubscriptionsTemplate(t *testing.T) {
	v := youtubeView{view: view{Active: "youtube", Youtube: true, AccountUser: "member", AccountCSRF: "nonce", SearchAction: youtubeRoot}, SubscriptionsEnabled: true, SubscriptionsPage: true, Subscriptions: []invidiousaccount.Subscription{{AuthorID: "UCabcdefghijklmnopqrstuv", Author: "<script>bad</script>"}}}
	var b bytes.Buffer
	render := func() string {
		t.Helper()
		b.Reset()
		if err := page.ExecuteTemplate(&b, "page.html", v); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	html := render()
	for _, want := range []string{`href="/browse/youtube/?subscriptions=1" aria-current="page"`, `action="/browse/youtube/subscriptions"`, `name="csrf" value="nonce"`, `name="channel" value="UCabcdefghijklmnopqrstuv"`, `>Unsubscribe</button>`} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %s", want)
		}
	}
	if strings.Contains(html, "<script>bad</script>") {
		t.Fatal("unescaped name")
	}
	v.SubscriptionsPage = false
	v.Watch = &invidious.WebPlayable{WebVideo: invidious.WebVideo{ID: "abcdefghijk"}, Token: "opaque", ChannelID: "UCabcdefghijklmnopqrstuv"}
	if !strings.Contains(render(), `>Subscribe</button>`) {
		t.Fatal("missing subscribe")
	}
	v.Subscribed = true
	if !strings.Contains(render(), `>Unsubscribe</button>`) {
		t.Fatal("missing unsubscribe")
	}
	v.SubscriptionsEnabled = false
	v.Subscribed = false
	if strings.Contains(render(), `action="/browse/youtube/subscriptions"`) {
		t.Fatal("disabled subscription form")
	}
}
