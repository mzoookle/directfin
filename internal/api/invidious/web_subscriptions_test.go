package invidious

import (
	"context"
	"directfin/internal/invidiousaccount"
	"testing"
)

type webFeedTestBackend struct{}

func (webFeedTestBackend) History(context.Context, GrantSubject, string, string, bool, string) ([]string, int) {
	return nil, 0
}
func (webFeedTestBackend) Subscriptions(context.Context, GrantSubject, string, invidiousaccount.Subscription, bool) ([]invidiousaccount.Subscription, int) {
	return nil, 0
}
func TestWebLatestUploadsCached(t *testing.T) {
	a := &Adapter{history: webFeedTestBackend{}, feed: &subscriptionFeed{jobs: make(chan struct{}, 2), workers: make(chan struct{}, 4)}}
	first := invidiousaccount.Subscription{Author: "First", AuthorID: "UCabcdefghijklmnopqrstuv"}
	second := invidiousaccount.Subscription{Author: "Second", AuthorID: "UCABCDEFGHIJKLMNOPQRSTUV"}
	local := invidiousaccount.Subscription{Author: "Local", AuthorID: "UCdf1234567890123456789B"}
	a.feed.remember(first.AuthorID, []feedEntry{{channel: first.AuthorID, id: "abcdefghijk", published: 10, row: map[string]any{"title": "Older", "author": "First"}}}, 0)
	a.feed.remember(second.AuthorID, []feedEntry{{channel: second.AuthorID, id: "abcdefghij2", published: 20, row: map[string]any{"title": "Newer", "author": "Second"}}}, 0)
	rows, partial, status := a.WebLatestUploads(context.Background(), []invidiousaccount.Subscription{first, second, local, first})
	if status != 200 || partial || len(rows) != 2 || rows[0].Video.ID != "abcdefghij2" || rows[1].Video.ID != "abcdefghijk" {
		t.Fatal(rows, partial, status)
	}
	a.feed.remember(second.AuthorID, nil, 503)
	rows, partial, status = a.WebLatestUploads(context.Background(), []invidiousaccount.Subscription{first, second})
	if status != 200 || !partial || len(rows) != 1 || rows[0].ChannelID != first.AuthorID {
		t.Fatal(rows, partial, status)
	}
	rows, partial, status = a.WebLatestUploads(context.Background(), []invidiousaccount.Subscription{local})
	if status != 200 || partial || len(rows) != 0 {
		t.Fatal(rows, partial, status)
	}
	_, _, status = a.WebLatestUploads(context.Background(), []invidiousaccount.Subscription{second})
	if status != 503 {
		t.Fatal(status)
	}
}
