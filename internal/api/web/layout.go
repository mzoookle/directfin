package web

import (
	"directfin/internal/library"
	"fmt"
	"net/url"
	"sort"
)

// Navigation uses only published library roots. No new storage, routes or permissions.
func (a *Adapter) decorateView(x *library.Index, v *view, parent string) {
	v.AccountCSRF = a.accountCSRF
	v.AccountAdmin = a.accountAdmin
	v.Youtube = a.Youtube
	for _, root := range x.Views {
		if root == nil {
			continue
		}
		link := "/browse/?parent=" + url.QueryEscape(root.ID)
		switch root.Name {
		case "Movies":
			v.MoviesLink = link
		case "TV Shows":
			v.TVLink = link
		}
	}
	switch {
	case v.Mixed:
		v.Active = "search"
	case v.Audio:
		v.Active = "music"
	case v.Home:
		v.Active = "home"
	default:
		// Walk the immutable index towards the collection root, with a bound for malformed data.
		for n := 0; parent != "" && n < 8; n++ {
			i := x.Items[parent]
			if i == nil {
				break
			}
			if i.Parent == "" {
				switch i.Name {
				case "Movies":
					v.Active = "film"
				case "TV Shows":
					v.Active = "tv"
				}
				break
			}
			parent = i.Parent
		}
	}
	if v.Home {
		counts := map[string]int{}
		for _, i := range x.Items {
			if i != nil {
				switch i.Type {
				case "Movie":
					counts["film"]++
				case "Series":
					counts["tv"]++
				}
			}
		}
		for _, tile := range []struct{ name, icon, link string }{{"Movies", "film", v.MoviesLink}, {"TV Shows", "tv", v.TVLink}, {"Music", "music", ""}} {
			if tile.icon == "music" && a.Music {
				continue
			}
			if tile.link == "" {
				detail := "Unavailable"
				if tile.icon == "music" {
					detail = "Disabled on this server"
				}
				v.Entries = append(v.Entries, entry{Name: tile.name, Icon: tile.icon, Disabled: true, Folder: true, Detail: detail})
			}
		}
		for j := range v.Entries {
			e := &v.Entries[j]
			if e.Disabled {
				continue
			}
			switch e.Icon {
			case "film":
				e.Detail = countLabel(counts["film"], "movie", "movies")
			case "tv":
				e.Detail = countLabel(counts["tv"], "show", "shows")
			case "music":
				if x.Music != nil {
					e.Detail = countLabel(len(x.Music.Tracks), "track", "tracks")
				} else {
					e.Detail = "Indexing music"
				}
			}
		}
	} else if v.MusicHome && x.Music != nil {
		for j := range v.Entries {
			e := &v.Entries[j]
			switch e.Icon {
			case "artists":
				e.Detail = countLabel(len(x.Music.Artists), "artist", "artists")
			case "album":
				e.Detail = countLabel(len(x.Music.Albums), "album", "albums")
			case "music":
				e.Detail = countLabel(len(x.Music.Tracks), "track", "tracks")
			}
		}
	}
	if v.Home || v.MusicHome {
		order := map[string]int{"film": 0, "tv": 1, "artists": 0, "album": 1, "music": 2}
		sort.SliceStable(v.Entries, func(i, j int) bool { return order[v.Entries[i].Icon] < order[v.Entries[j].Icon] })
	}
}

func countLabel(n int, singular, plural string) string {
	if n == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", n, plural)
}
