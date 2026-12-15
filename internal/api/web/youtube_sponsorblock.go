package web

import (
	"context"
	"directfin/internal/sponsorblock"
	"encoding/json"
	"net/http"
	"net/url"
)

const sponsorBlockEnv = sponsorblock.Env
const sponsorBlockMaxBody = sponsorblock.MaxBody

type sponsorSegment = sponsorblock.Segment
type sponsorBlockClient struct{ client *sponsorblock.Client }

func newSponsorBlock(raw string) (*sponsorBlockClient, error) {
	c, err := sponsorblock.New(raw)
	if err != nil || c == nil {
		return nil, err
	}
	return &sponsorBlockClient{client: c}, nil
}
func (s *sponsorBlockClient) segments(ctx context.Context, id string) ([]sponsorSegment, int) {
	return s.client.Segments(ctx, id)
}
func (b *multiuserBrowser) serveYoutubeSponsorBlock(w http.ResponseWriter, r *http.Request, q url.Values) {
	if b.sponsorBlock == nil {
		http.NotFound(w, r)
		return
	}
	if len(q) != 1 || len(q["v"]) != 1 || !sponsorblock.ValidVideoID(q.Get("v")) {
		http.Error(w, "Invalid video identifier", 400)
		return
	}
	rows, status := b.sponsorBlock.segments(r.Context(), q.Get("v"))
	if !b.youtubeRecheck(w, r) {
		return
	}
	if status != 200 {
		http.Error(w, "SponsorBlock unavailable", status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	_ = json.NewEncoder(w).Encode(rows)
}
