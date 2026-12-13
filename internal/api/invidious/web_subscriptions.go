package invidious

import (
	"context"
	"directfin/internal/invidiousaccount"
	"net/http"
	"sort"
	"sync"
	"time"
)

func (a *Adapter) WebSubscriptionsEnabled() bool {
	_, ok := a.history.(SubscriptionBackend)
	return ok && a.feed != nil
}

// Resolve a public channel with the existing fixed-origin lookup. No browser
// cookie, API key, or synthetic local artist ID is forwarded upstream.
func (a *Adapter) WebSubscription(r *http.Request, id string) (invidiousaccount.Subscription, int) {
	if !a.WebSubscriptionsEnabled() {
		return invidiousaccount.Subscription{}, 404
	}
	if !invidiousaccount.ValidChannel(id) || invidiousaccount.LocalArtist(id) {
		return invidiousaccount.Subscription{}, 400
	}
	name, status := a.subscriptionName(r, GrantSubject{}, id)
	if status != 0 {
		return invidiousaccount.Subscription{}, status
	}
	return invidiousaccount.Subscription{AuthorID: id, Author: name}, 200
}

type WebUpload struct {
	Video     WebVideo
	ChannelID string
	Published int64
}

// WebLatestUploads uses the same cache, worker limits and rate-limit backoff as
// the API feed. The caller must recheck the subscription list before disclosure.
func (a *Adapter) WebLatestUploads(ctx context.Context, subs []invidiousaccount.Subscription) ([]WebUpload, bool, int) {
	if !a.WebSubscriptionsEnabled() {
		return nil, false, 404
	}
	select {
	case a.feed.jobs <- struct{}{}:
		defer func() { <-a.feed.jobs }()
	default:
		return nil, false, 429
	}
	ctx, cancel := context.WithTimeout(ctx, feedDeadline)
	defer cancel()
	var rows []feedEntry
	var missing []string
	seen := map[string]bool{}
	successes, failures := 0, 0
	limited := false
	for _, sub := range subs {
		id := sub.AuthorID
		if !sub.Valid() || invidiousaccount.LocalArtist(id) || seen[id] {
			continue
		}
		seen[id] = true
		if v, ok := a.feed.cached(id, time.Now()); ok {
			if v.status == 0 {
				successes++
				rows = append(rows, v.rows...)
			} else {
				failures++
				limited = limited || v.status == 429
			}
		} else {
			missing = append(missing, id)
		}
	}
	if len(missing) > feedChannelLimit {
		failures += len(missing) - feedChannelLimit
		missing = missing[:feedChannelLimit]
	}
	if len(missing) > 0 {
		fetchCtx, stop := context.WithTimeout(ctx, feedFetchDeadline)
		type result struct {
			rows   []feedEntry
			status int
		}
		results := make(chan result, len(missing))
		jobs := make(chan string, len(missing))
		for _, id := range missing {
			jobs <- id
		}
		close(jobs)
		var wg sync.WaitGroup
		for i := 0; i < min(4, len(missing)); i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for id := range jobs {
					if fetchCtx.Err() != nil {
						results <- result{nil, 503}
						continue
					}
					items, code := a.fetchFeedChannel(fetchCtx, id)
					if fetchCtx.Err() == nil && code != 429 {
						a.feed.remember(id, items, code)
					}
					results <- result{items, code}
				}
			}()
		}
		wg.Wait()
		stop()
		close(results)
		for res := range results {
			if res.status == 0 {
				successes++
				rows = append(rows, res.rows...)
			} else {
				failures++
				limited = limited || res.status == 429
			}
		}
	}
	if ctx.Err() != nil {
		return nil, false, 503
	}
	if successes == 0 && failures > 0 {
		if limited {
			return nil, false, 429
		}
		return nil, false, 503
	}
	sort.Slice(rows, func(i, j int) bool { return feedLess(rows[i], rows[j]) })
	out := make([]WebUpload, 0, min(len(rows), feedRowLimit))
	seen = map[string]bool{}
	for _, row := range rows {
		if seen[row.id] || !webVideoID(row.id) {
			continue
		}
		title, _ := row.row["title"].(string)
		author, _ := row.row["author"].(string)
		if title == "" {
			continue
		}
		seen[row.id] = true
		out = append(out, WebUpload{WebVideo{row.id, title, author}, row.channel, row.published})
		if len(out) == feedRowLimit {
			break
		}
	}
	return out, failures > 0, 200
}
