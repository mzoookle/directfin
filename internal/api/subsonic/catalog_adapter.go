package subsonic

import (
	"context"
	"directfin/internal/library"
	"net/url"
)

// Preserve the local page and apply offsets to the remote tail, independently
// for artists and albums. Never hide a local result in favor of a catalog hit.
func catalogPageWanted(p *RemoteMusic, total, visible, offset, count int) bool {
	return p.HasCatalog() && count > visible && offset < total+remoteResultLimit && (p.CatalogCombined() || total == 0)
}
func (a *Adapter) catalogSearchPages(ctx context.Context, q url.Values, ars []*library.Artist, als []*library.Album) ([]M, []M) {
	ao, ac := num(q, "artistOffset", 0, 1<<30), num(q, "artistCount", 20, 500)
	lo, lc := num(q, "albumOffset", 0, 1<<30), num(q, "albumCount", 20, 500)
	ar, al := list(page(ars, ao, ac), artist), list(page(als, lo, lc), album)
	rars, rals := a.Remote.Discover(ctx, q.Get("query"), catalogPageWanted(a.Remote, len(ars), len(ar), ao, ac), catalogPageWanted(a.Remote, len(als), len(al), lo, lc))
	ar = append(ar, list(page(rars, max(0, ao-len(ars)), ac-len(ar)), CatalogArtist.Subsonic)...)
	al = append(al, list(page(rals, max(0, lo-len(als)), lc-len(al)), CatalogAlbum.Subsonic)...)
	return ar, al
}

func (a *Adapter) catalogArtist(ctx context.Context, id string, m *library.Music) (M, error) {
	ar, releases, err := a.Remote.BrowseArtist(ctx, id)
	if err != nil {
		return nil, err
	}
	// Include local releases first. Keep the remote edition even when a local
	// album shares its name: the local copy may be incomplete or a different edition.
	rows := list(LocalAlbumsForArtist(m, ar.Name), album)
	rows = append(rows, list(releases, CatalogAlbum.Subsonic)...)
	v := ar.Subsonic()
	v["album"], v["albumCount"] = rows, len(rows)
	return v, nil
}
func (a *Adapter) localArtistWithCatalog(ctx context.Context, ar *library.Artist) M {
	v := artist(ar)
	rows := list(ar.Albums, album)
	rows = append(rows, list(a.Remote.AlbumsForLocalArtist(ctx, ar.Name), CatalogAlbum.Subsonic)...)
	v["album"], v["albumCount"] = rows, len(rows)
	return v
}
func (a *Adapter) catalogAlbum(ctx context.Context, id string, m *library.Music) (M, error) {
	al, tracks, err := a.Remote.BrowseAlbum(ctx, id, m)
	if err != nil {
		return nil, err
	}
	v := al.Subsonic()
	rows := make([]M, 0, len(tracks))
	duration := 0
	for _, t := range tracks {
		var row M
		if t.Local != nil {
			row = song(t.Local)
		} else {
			row = t.RemoteSong()
		}
		// Keep the original playable ID; contextual ordering belongs to the
		// catalog album rather than the local recording's disc numbering.
		row["track"], row["discNumber"] = t.Number, 1
		rows = append(rows, row)
		duration += t.Duration
	}
	v["song"], v["songCount"], v["duration"] = rows, len(rows), duration
	// Track artwork uses the existing validated Invidious thumbnail route.
	if !al.HasArtwork() && len(tracks) > 0 {
		v["coverArt"] = tracks[0].Remote.ID
	}
	return v, nil
}

// Similar-song results use the same playable IDs and source preference as Web.
// Unsupported seeds and an unavailable optional service retain the empty-list
// behavior; normal local playback is unaffected.
func (a *Adapter) catalogSimilarSongs(ctx context.Context, id string, m *library.Music, count int) []M {
	rows := []M{}
	tracks, err := a.Remote.Radio(ctx, id, m, count)
	if err != nil {
		return rows
	}
	for _, t := range tracks {
		if t.Local != nil {
			rows = append(rows, song(t.Local))
		} else {
			rows = append(rows, t.RemoteSong())
		}
	}
	return rows
}
