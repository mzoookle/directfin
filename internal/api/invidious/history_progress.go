package invidious

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"directfin/internal/invidiousaccount"
)

type ProgressBackend interface {
	Progress(context.Context, GrantSubject, string, string, invidiousaccount.Progress) (invidiousaccount.Progress, int)
}

var progressLocalID = regexp.MustCompile(`^df[A-Za-z0-9_-]{8}B$`)
var progressLease = regexp.MustCompile(`^[0-9a-f]{32}$`)

const progressMaxMS = 7 * 24 * 60 * 60 * 1000

func (a *Adapter) serveHistoryProgress(w http.ResponseWriter, r *http.Request, subject GrantSubject, q url.Values, id string) {
	backend, ok := a.history.(ProgressBackend)
	if !ok {
		fail(w, 501, "account progress not implemented")
		return
	}
	if len(q) != 0 || !historyID.MatchString(id) || progressLocalID.MatchString(id) {
		fail(w, 400, "invalid progress request")
		return
	}
	var p invidiousaccount.Progress
	op := ""
	switch r.Method {
	case http.MethodGet, http.MethodPost:
		if r.ContentLength != 0 {
			fail(w, 400, "unexpected request body")
			return
		}
		op = "progress-get"
		if r.Method == http.MethodPost {
			op = "progress-start"
		}
	case http.MethodPut:
		op = "progress-put"
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			fail(w, 400, "invalid progress request")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		// Pointers distinguish omitted/null values from an intentional zero.
		var body struct {
			PositionMS *int64 `json:"positionMs"`
			DurationMS *int64 `json:"durationMs"`
			Lease      string `json:"lease"`
			Sequence   int64  `json:"sequence"`
		}
		if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF || body.PositionMS == nil || body.DurationMS == nil || !progressLease.MatchString(body.Lease) || body.Sequence < 1 {
			fail(w, 400, "invalid progress request")
			return
		}
		p = invidiousaccount.Progress{PositionMS: *body.PositionMS, DurationMS: *body.DurationMS, Lease: body.Lease, Sequence: body.Sequence}
		if p.PositionMS < 0 || p.PositionMS > progressMaxMS || p.DurationMS < 0 || p.DurationMS > progressMaxMS || (p.DurationMS > 0 && p.PositionMS > p.DurationMS) {
			fail(w, 400, "invalid progress request")
			return
		}
	default:
		w.Header().Set("Allow", "GET, POST, PUT")
		fail(w, 405, "method not allowed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	result, status := backend.Progress(ctx, subject, op, id, p)
	w.Header().Set("Cache-Control", "no-store")
	if status == 409 {
		fail(w, 409, "playback session changed")
		return
	}
	if status == 400 {
		fail(w, 400, "invalid progress request")
		return
	}
	if status != 0 {
		authFailure(w, status)
		return
	}
	if r.Method == http.MethodPut {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}
