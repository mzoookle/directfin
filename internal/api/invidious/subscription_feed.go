package invidious

import (
	"context"
	"directfin/internal/invidiousaccount"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	feedDeadline      = 5 * time.Second
	feedFetchDeadline = 3500 * time.Millisecond
	feedChannelLimit  = 16 // maximum new upstream requests per feed
	feedChannelRows   = 12
	feedCacheLimit    = 128
	feedRowLimit      = 500
	feedCacheTTL      = 90 * time.Second
	feedFailureTTL    = 15 * time.Second
)

type feedEntry struct {
	channel, id string
	published   int64
	row         map[string]any // immutable after construction; no account data in public cache
}
type feedCacheEntry struct {
	rows    []feedEntry
	status  int
	expires time.Time
}
type subscriptionFeed struct {
	jobs       chan struct{}
	workers    chan struct{}
	mu         sync.Mutex
	cache      map[string]feedCacheEntry
	retryUntil time.Time
}

// A rate limit applies to the configured upstream, not a user account. Stop
// admitting new feed fetches while the upstream asks us to back off.
func (f *subscriptionFeed) retryDelay() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	remaining := time.Until(f.retryUntil)
	if remaining <= 0 {
		return 0
	}
	return int((remaining + time.Second - 1) / time.Second)
}
func (f *subscriptionFeed) backoff(raw string) {
	now := time.Now()
	delay := feedFailureTTL
	if seconds, err := strconv.ParseInt(raw, 10, 64); err == nil && seconds >= 0 {
		delay = time.Duration(min(seconds, 3600)) * time.Second
	} else if when, err := http.ParseTime(raw); err == nil {
		delay = min(time.Hour, when.Sub(now))
	}
	delay = max(time.Second, delay)
	f.mu.Lock()
	defer f.mu.Unlock()
	if until := now.Add(delay); until.After(f.retryUntil) {
		f.retryUntil = until
	}
}
func (f *subscriptionFeed) cached(id string, now time.Time) (feedCacheEntry, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.cache[id]
	return v, ok && now.Before(v.expires)
}
func (f *subscriptionFeed) remember(id string, rows []feedEntry, status int) {
	// Do not retain a response after its request was cancelled; the caller
	// checks cancellation. Failures are short cooldown markers, not feed rows.
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cache == nil {
		f.cache = make(map[string]feedCacheEntry)
	}
	if _, ok := f.cache[id]; !ok && len(f.cache) >= feedCacheLimit {
		var oldest string
		var expiry time.Time
		for k, v := range f.cache {
			if oldest == "" || v.expires.Before(expiry) || (v.expires.Equal(expiry) && k < oldest) {
				oldest, expiry = k, v.expires
			}
		}
		delete(f.cache, oldest)
	}
	ttl := feedCacheTTL
	if status != 0 {
		ttl = feedFailureTTL
		rows = nil
	}
	f.cache[id] = feedCacheEntry{rows, status, time.Now().Add(ttl)}
}
func feedLess(a, b feedEntry) bool {
	if a.published != b.published {
		return a.published > b.published
	}
	if a.id != b.id {
		return a.id < b.id
	}
	return a.channel < b.channel
}
func feedInsert(rows []feedEntry, item feedEntry, limit int) []feedEntry {
	i := sort.Search(len(rows), func(i int) bool { return !feedLess(rows[i], item) })
	if i >= limit {
		return rows
	}
	rows = append(rows, feedEntry{})
	copy(rows[i+1:], rows[i:])
	rows[i] = item
	if len(rows) > limit {
		rows[len(rows)-1] = feedEntry{}
		rows = rows[:limit]
	}
	return rows
}

func feedPublished(raw json.RawMessage) int64 {
	var n int64
	if json.Unmarshal(raw, &n) == nil && n > 0 {
		return n
	}
	var date string
	if json.Unmarshal(raw, &date) == nil {
		if t, err := time.Parse(time.RFC3339, date); err == nil {
			return t.Unix()
		}
	}
	return 0
}
func feedPublic(value *string) bool {
	return value == nil || strings.EqualFold(strings.TrimSpace(*value), "public")
}

// Only the fixed public channel uploads route is used. Project known scalar
// fields, rather than retaining arbitrary upstream URLs, nested formats or IDs.
func (a *Adapter) fetchFeedChannel(ctx context.Context, id string) ([]feedEntry, int) {
	if !invidiousaccount.ValidChannel(id) || invidiousaccount.LocalArtist(id) {
		return nil, 502
	}
	select {
	case a.feed.workers <- struct{}{}:
		defer func() { <-a.feed.workers }()
	case <-ctx.Done():
		return nil, 503
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	case <-ctx.Done():
		return nil, 503
	}
	if a.feed.retryDelay() > 0 {
		return nil, 429
	}
	target := *a.origin
	target.Path = "/api/v1/channels/" + id + "/videos"
	target.RawQuery = "sort_by=newest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, 502
	}
	req.Header.Set("Accept", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return nil, 502
	}
	defer res.Body.Close()
	if res.StatusCode == 429 || res.Header.Get("Retry-After") != "" {
		a.feed.backoff(res.Header.Get("Retry-After"))
		return nil, 429
	}
	if res.StatusCode != 200 {
		return nil, 502
	}
	typ, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" {
		return nil, 502
	}
	const limit = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(raw) > limit {
		return nil, 502
	}
	var obj struct {
		Videos []json.RawMessage `json:"videos"`
	}
	if json.Unmarshal(raw, &obj) != nil || obj.Videos == nil {
		return nil, 502
	}
	rows := make([]feedEntry, 0, feedChannelRows)
	seen := map[string]bool{}
	for _, raw := range obj.Videos {
		var v struct {
			ID            string          `json:"videoId"`
			Title         string          `json:"title"`
			Author        string          `json:"author"`
			AuthorID      string          `json:"authorId"`
			Published     json.RawMessage `json:"published"`
			Duration      int             `json:"lengthSeconds"`
			IsListed      *bool           `json:"isListed"`
			Paid          bool            `json:"paid"`
			Premium       bool            `json:"premium"`
			Live          bool            `json:"liveNow"`
			Upcoming      bool            `json:"isUpcoming"`
			Private       bool            `json:"isPrivate"`
			Unlisted      bool            `json:"isUnlisted"`
			MembersOnly   bool            `json:"membersOnly"`
			IsMembersOnly bool            `json:"isMembersOnly"`
			Visibility    *string         `json:"visibility"`
			Privacy       *string         `json:"privacy"`
		}
		if json.Unmarshal(raw, &v) != nil {
			continue
		}
		published := feedPublished(v.Published)
		if !historyID.MatchString(v.ID) || localTrackPattern.MatchString(v.ID) || seen[v.ID] || v.AuthorID != id || !invidiousaccount.ValidName(v.Author) || strings.TrimSpace(v.Title) == "" || len(v.Title) > 1024 || strings.IndexFunc(v.Title, unicode.IsControl) >= 0 || published <= 0 || published > time.Now().Unix()+300 || v.Duration < 0 || v.Duration > 7*86400 || (v.IsListed != nil && !*v.IsListed) || v.Paid || v.Premium || v.Live || v.Upcoming || v.Private || v.Unlisted || v.MembersOnly || v.IsMembersOnly || !feedPublic(v.Visibility) || !feedPublic(v.Privacy) {
			continue
		}
		seen[v.ID] = true
		row := map[string]any{"type": "video", "videoId": v.ID, "title": v.Title, "author": v.Author, "authorId": id, "authorUrl": "/channel/" + id, "published": published, "lengthSeconds": v.Duration, "videoThumbnails": localImages("/vi/" + v.ID + "/mqdefault.jpg"), "liveNow": false, "isUpcoming": false}
		if v.IsListed != nil {
			row["isListed"] = *v.IsListed
		}
		rows = feedInsert(rows, feedEntry{id, v.ID, published, row}, feedChannelRows)
	}
	// An actual empty list is valid; an entirely unreadable/non-admitted list
	// is not proof of a healthy empty channel, so surface a partial feed.
	if len(obj.Videos) > 0 && len(rows) == 0 {
		return nil, 502
	}
	return rows, 0
}

func (a *Adapter) serveSubscriptionFeed(w http.ResponseWriter, r *http.Request, subject GrantSubject, q url.Values, b SubscriptionBackend) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		fail(w, 405, "method not allowed")
		return
	}
	if !historyQuery(q, true) || r.ContentLength != 0 {
		fail(w, 400, "invalid feed request")
		return
	}
	page, size := 1, 100
	for _, p := range []struct {
		key    string
		target *int
		max    int
	}{{"page", &page, 10000}, {"max_results", &size, 200}} {
		if q.Has(p.key) {
			n, err := strconv.Atoi(q.Get(p.key))
			if err != nil || n < 1 || n > p.max || strconv.Itoa(n) != q.Get(p.key) {
				fail(w, 400, "invalid feed pagination")
				return
			}
			*p.target = n
		}
	}
	mode := "combined"
	if h := r.Header.Values(MusicSourceHeader); len(h) != 0 {
		if !musicMode(r) || len(h) != 1 || (h[0] != "local" && h[0] != "remote" && h[0] != "combined") {
			fail(w, 400, "invalid music source")
			return
		}
		mode = h[0]
	}
	select {
	case a.feed.jobs <- struct{}{}:
		defer func() { <-a.feed.jobs }()
	default:
		w.Header().Set("Retry-After", "2")
		fail(w, 429, "feed busy")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), feedDeadline)
	defer cancel()
	list := func() ([]invidiousaccount.Subscription, int) {
		return b.Subscriptions(ctx, subject, "list", invidiousaccount.Subscription{}, a.local != nil)
	}
	subs, status := list()
	if status != 0 {
		authFailure(w, status)
		return
	}
	var localIDs, remoteIDs []string
	seen := map[string]bool{}
	for _, sub := range subs {
		if !sub.Valid() || seen[sub.AuthorID] {
			continue
		}
		seen[sub.AuthorID] = true
		if invidiousaccount.LocalArtist(sub.AuthorID) {
			if mode != "remote" && a.local != nil {
				localIDs = append(localIDs, sub.AuthorID)
			}
		} else if mode != "local" {
			remoteIDs = append(remoteIDs, sub.AuthorID)
		}
	}
	var rows []feedEntry
	successes, failures, limited := 0, 0, false
	// Read cached public rows for all followed channels first, then refresh a
	// bounded number of misses in subscription order. A subsequent refresh can
	// advance to other channels while the earlier cache entries are fresh.
	var missing []string
	for _, id := range remoteIDs {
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
	if len(missing) != 0 {
		fetchCtx, stop := context.WithTimeout(ctx, feedFetchDeadline)
		type result struct {
			id     string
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
						results <- result{id, nil, 503}
						continue
					}
					items, code := a.fetchFeedChannel(fetchCtx, id)
					if fetchCtx.Err() == nil && code != 429 {
						a.feed.remember(id, items, code)
					}
					results <- result{id, items, code}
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
	// Assemble private rows after upstream work from the current immutable
	// snapshot. Never cache private rows or send synthetic IDs upstream.
	if len(localIDs) != 0 {
		if status := a.localAllowed(r.WithContext(ctx), subject); status != 0 && status != 403 {
			authFailure(w, status)
			return
		} else if status == 0 {
			v, code := a.local.view()
			if code != 0 {
				failures++
			} else {
				allowed := map[string]bool{}
				for _, id := range localIDs {
					if v.artist(id) != nil {
						allowed[id] = true
					}
				}
				localRows := make([]feedEntry, 0)
				for _, t := range v.music.Tracks {
					if ctx.Err() != nil {
						break
					}
					if !v.playable(t) || t.Modified <= 0 {
						continue
					}
					channel := LocalArtistID(t.ArtistID)
					if !allowed[channel] {
						continue
					}
					row := v.trackRow(t)
					published := t.Modified / int64(time.Second)
					row["published"] = published
					row["publishedText"] = "Local file modified"
					localRows = feedInsert(localRows, feedEntry{channel, LocalTrackID(t.ID), published, row}, feedRowLimit)
				}
				rows = append(rows, localRows...)
				successes++
			}
		}
	}
	// Recheck credential, permission and current subscriptions transactionally
	// before returning any results, including cached rows. Concurrent removals
	// cannot expose a channel that is no longer followed at this check.
	current, status := list()
	if status != 0 {
		authFailure(w, status)
		return
	}
	if ctx.Err() != nil {
		fail(w, 503, "feed unavailable")
		return
	}
	allowed := map[string]bool{}
	for _, sub := range current {
		allowed[sub.AuthorID] = true
	}
	sort.Slice(rows, func(i, j int) bool { return feedLess(rows[i], rows[j]) })
	unique := make([]map[string]any, 0, min(len(rows), feedRowLimit))
	seen = map[string]bool{}
	for _, row := range rows {
		if allowed[row.channel] && !seen[row.id] {
			seen[row.id] = true
			unique = append(unique, row.row)
			if len(unique) == feedRowLimit {
				break
			}
		}
	}
	if len(unique) == 0 && successes == 0 && failures > 0 {
		if limited {
			w.Header().Set("Retry-After", strconv.Itoa(max(1, a.feed.retryDelay())))
			fail(w, 429, "upstream feed rate limited")
		} else {
			fail(w, 503, "feed unavailable")
		}
		return
	}
	if failures > 0 {
		w.Header().Set("X-Directfin-Feed-Partial", "true")
	}
	start := min((page-1)*size, len(unique))
	end := min(start+size, len(unique))
	body, err := json.Marshal(map[string]any{"videos": unique[start:end], "notifications": []any{}})
	if err != nil || len(body) > maxBody {
		fail(w, 503, "feed unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}
