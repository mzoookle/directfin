package invidious

import (
	"directfin/internal/sponsorblock"
	"encoding/json"
	"net/http"
	"os"
	"strings"
)

const sponsorBlockPath = "/api/v1/sponsorblock/"

type adapterSponsorBlock = sponsorblock.Client

func (a *Adapter) initSponsorBlock() error {
	c, err := sponsorblock.New(os.Getenv(sponsorblock.Env))
	if err != nil {
		return err
	}
	a.sponsorBlock = c
	return nil
}

// Playback metadata, not an account-library operation. Use the same header
// authorizer as video playback, including credential and permission rechecks.
func (a *Adapter) serveSponsorBlock(w http.ResponseWriter, r *http.Request) {
	subject, status := a.authorize(r)
	if status != 0 {
		authFailure(w, status)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		fail(w, 405, "method not allowed")
		return
	}
	id := strings.TrimPrefix(r.URL.Path, sponsorBlockPath)
	if !sponsorblock.ValidVideoID(id) || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		fail(w, 400, "invalid SponsorBlock request")
		return
	}
	if a.sponsorBlock == nil {
		fail(w, 404, "SponsorBlock unavailable")
		return
	}
	rows, status := a.sponsorBlock.Segments(r.Context(), id)
	if a.auth != nil {
		if status := a.authorizeGrant(r, subject); status != 0 {
			authFailure(w, status)
			return
		}
	}
	if status != 200 {
		fail(w, status, "SponsorBlock unavailable")
		return
	}
	// Return the exact video only, using the existing Android hash-bucket parser.
	type segment struct {
		Segment       [2]float64 `json:"segment"`
		Category      string     `json:"category"`
		ActionType    string     `json:"actionType"`
		VideoDuration float64    `json:"videoDuration,omitempty"`
	}
	type bucket struct {
		VideoID  string    `json:"videoID"`
		Segments []segment `json:"segments"`
	}
	result := bucket{VideoID: id, Segments: make([]segment, 0, len(rows))}
	for _, row := range rows {
		result.Segments = append(result.Segments, segment{[2]float64{row.Start, row.End}, row.Category, "skip", row.Duration})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	_ = json.NewEncoder(w).Encode([]bucket{result})
}
