package invidious

import (
	"context"
	"directfin/internal/invidiousaccount"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Subscriptions uses the same account session as history; the backend must
// recheck the credential and permissions transactionally before every operation.
type SubscriptionBackend interface {
	Subscriptions(context.Context, GrantSubject, string, invidiousaccount.Subscription, bool) ([]invidiousaccount.Subscription, int)
}

const subscriptionsRoot = "/api/v1/auth/subscriptions"

func (a *Adapter) serveSubscriptions(w http.ResponseWriter, r *http.Request, subject GrantSubject, q url.Values, b SubscriptionBackend) {
	if !historyQuery(q, false) || r.ContentLength != 0 {
		fail(w, 400, "invalid subscription request")
		return
	}
	op := "list"
	row := invidiousaccount.Subscription{}
	if r.URL.Path != subscriptionsRoot {
		row.AuthorID = strings.TrimPrefix(r.URL.Path, subscriptionsRoot+"/")
		if !invidiousaccount.ValidChannel(row.AuthorID) {
			fail(w, 400, "invalid channel identifier")
			return
		}
		switch r.Method {
		case http.MethodPost:
			op = "add"
		case http.MethodDelete:
			op = "delete"
		default:
			w.Header().Set("Allow", "POST, DELETE")
			fail(w, 405, "method not allowed")
			return
		}
	} else if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		fail(w, 405, "method not allowed")
		return
	}
	if op == "add" {
		// Resolve only the selected channel, never send account credentials or the
		// subscription collection upstream. Synthetic IDs stay entirely local.
		name, status := a.subscriptionName(r, subject, row.AuthorID)
		if status != 0 {
			if status == 401 || status == 403 || status == 429 {
				authFailure(w, status)
			} else {
				fail(w, status, "channel unavailable")
			}
			return
		}
		row.Author = name
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	rows, status := b.Subscriptions(ctx, subject, op, row, a.local != nil)
	if status != 0 {
		if status == 409 {
			fail(w, 409, "subscription limit reached")
		} else {
			authFailure(w, status)
		}
		return
	}
	if op != "list" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if rows == nil {
		rows = []invidiousaccount.Subscription{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(rows)
}

func (a *Adapter) subscriptionName(r *http.Request, subject GrantSubject, id string) (string, int) {
	if invidiousaccount.LocalArtist(id) {
		if a.local == nil {
			return "", 404
		}
		if status := a.localAllowed(r, subject); status != 0 {
			return "", status
		}
		v, status := a.local.view()
		if status != 0 {
			return "", status
		}
		ar := v.artist(id)
		if ar == nil {
			return "", 404
		}
		name := strings.TrimSpace(ar.Name)
		if !invidiousaccount.ValidName(name) {
			return "", 404
		}
		return name, 0
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		return "", 503
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	target := *a.origin
	target.Path = "/api/v1/channels/" + id
	target.RawQuery = "fields=author%2CauthorId%2CisListed"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return "", 502
	}
	req.Header.Set("Accept", "application/json")
	res, err := a.client.Do(req)
	if err != nil {
		return "", 502
	}
	defer res.Body.Close()
	if res.StatusCode == 404 || res.StatusCode == 410 {
		return "", 404
	}
	if res.StatusCode == 429 {
		return "", 429
	}
	if res.StatusCode != 200 {
		return "", 502
	}
	mt, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		return "", 502
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, (64<<10)+1))
	if err != nil || len(raw) > 64<<10 {
		return "", 502
	}
	var ch struct {
		invidiousaccount.Subscription
		IsListed *bool `json:"isListed"`
	}
	if json.Unmarshal(raw, &ch) != nil || ch.AuthorID != id || (ch.IsListed != nil && !*ch.IsListed) {
		return "", 502
	}
	ch.Author = strings.TrimSpace(ch.Author)
	if !ch.Valid() {
		return "", 502
	}
	return ch.Author, 0
}
