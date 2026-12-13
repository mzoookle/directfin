package invidious

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

func (a *Adapter) WebHistoryEnabled() bool { return a.history != nil }

// WebHistoryVideos returns only validated display metadata, preserving order.
// Missing/private/failed metadata leaves a removable ID-only history entry.
// Bound both the batch size and total time, sharing the normal metadata slots.
func (a *Adapter) WebHistoryVideos(ctx context.Context, ids []string) []WebVideo {
	if len(ids) > 12 {
		ids = ids[:12]
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out := make([]WebVideo, len(ids))
	var wg sync.WaitGroup
	jobs := make(chan int, len(ids))
	for i, id := range ids {
		out[i] = WebVideo{ID: id, Title: "Video " + id, Author: "Metadata unavailable"}
		jobs <- i
	}
	close(jobs)
	for n := 0; n < min(4, len(ids)); n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				id := ids[i]
				if ctx.Err() != nil || !webVideoID(id) {
					continue
				}
				body, _, status := a.webFetch(ctx, "/api/v1/videos/"+id, "local=true", false)
				if status != 200 {
					continue
				}
				var v struct {
					ID       string `json:"videoId"`
					Title    string `json:"title"`
					Author   string `json:"author"`
					Listed   *bool  `json:"isListed"`
					Private  bool   `json:"isPrivate"`
					Unlisted bool   `json:"isUnlisted"`
				}
				if json.Unmarshal(body, &v) == nil && v.ID == id && !v.Private && !v.Unlisted &&
					(v.Listed == nil || *v.Listed) && strings.TrimSpace(v.Title) != "" && len(v.Title) <= 1024 && len(v.Author) <= 512 {
					out[i] = WebVideo{ID: id, Title: v.Title, Author: v.Author}
				}
			}
		}()
	}
	wg.Wait()
	return out
}
