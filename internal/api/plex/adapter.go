// Package plex implements a deliberately small, local-token, read-only Plex API subset.
package plex

import (
	"crypto/subtle"
	"directfin/internal/library"
	"directfin/internal/streaming"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type M = map[string]any
type Adapter struct {
	Store                   *library.Store
	Token, ServerID, Origin string
}

func kind(i *library.Item) string {
	switch i.Type {
	case "Movie":
		return "movie"
	case "Series":
		return "show"
	case "Season":
		return "season"
	case "Episode":
		return "episode"
	}
	return ""
}
func typeNum(i *library.Item) string {
	switch i.Type {
	case "Movie":
		return "1"
	case "Series":
		return "2"
	case "Season":
		return "3"
	case "Episode":
		return "4"
	}
	return ""
}
func section(x *library.Index, i *library.Item) string {
	for i != nil {
		if i.Type == "CollectionFolder" {
			return i.ID
		}
		i = x.Items[i.Parent]
	}
	return ""
}
func (s *Adapter) identity() M {
	return M{"friendlyName": "Directfin", "machineIdentifier": s.ServerID, "version": "1.41.0.0", "size": 0}
}
func metadata(x *library.Index, i *library.Item) M {
	m := M{"ratingKey": i.ID, "key": "/library/metadata/" + i.ID, "title": i.Name, "type": kind(i), "librarySectionID": section(x, i)}
	if i.Year > 0 {
		m["year"] = i.Year
	}
	if i.Primary != "" {
		m["thumb"] = "/library/metadata/" + i.ID + "/thumb"
	}
	if i.Backdrop != "" {
		m["art"] = "/library/metadata/" + i.ID + "/art"
	}
	guids := []M{}
	for _, k := range []string{"Tmdb", "Imdb", "Tvdb"} {
		if v := i.Providers[k]; v != "" {
			guids = append(guids, M{"id": strings.ToLower(k) + "://" + v})
		}
	}
	m["Guid"] = guids
	if i.Type == "Season" || i.Type == "Episode" {
		m["index"] = i.Number
		m["parentRatingKey"] = i.Parent
		if p := x.Items[i.Parent]; p != nil {
			m["parentTitle"] = p.Name
		}
	}
	if i.Type == "Episode" {
		m["parentIndex"] = i.SeasonNumber
		m["grandparentRatingKey"] = i.Series
		if p := x.Items[i.Series]; p != nil {
			m["grandparentTitle"] = p.Name
		}
	}
	if len(i.Files) > 0 {
		med := []M{}
		for _, f := range i.Files {
			id := i.ID + "-" + library.ID(f)
			ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(f), "."))
			part := M{"id": id, "key": "/library/parts/" + id + "/file." + ext, "file": filepath.Base(f), "container": ext, "size": i.Sizes[f]}
			med = append(med, M{"id": id, "container": ext, "Part": []M{part}})
		}
		m["Media"] = med
	}
	return m
}
func xmlNode(e *xml.Encoder, name string, m M) error {
	start := xml.StartElement{Name: xml.Name{Local: name}}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		switch v := m[k].(type) {
		case []M:
		case M:
		default:
			start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: k}, Value: fmt.Sprint(v)})
		}
	}
	if err := e.EncodeToken(start); err != nil {
		return err
	}
	for _, k := range keys {
		switch v := m[k].(type) {
		case []M:
			for _, child := range v {
				name := k
				if k == "Metadata" {
					switch child["type"] {
					case "movie", "episode":
						name = "Video"
					case "show", "season":
						name = "Directory"
					}
				}
				if err := xmlNode(e, name, child); err != nil {
					return err
				}
			}
		case M:
			if err := xmlNode(e, k, v); err != nil {
				return err
			}
		}
	}
	return e.EncodeToken(start.End())
}
func write(w http.ResponseWriter, r *http.Request, m M) {
	if strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json") {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(M{"MediaContainer": m})
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	e := xml.NewEncoder(w)
	_ = xmlNode(e, "MediaContainer", m)
	_ = e.Flush()
}
func number(v string, fallback int) int {
	n, e := strconv.Atoi(v)
	if e != nil || n < 0 {
		return fallback
	}
	return n
}
func (s *Adapter) list(w http.ResponseWriter, r *http.Request, x *library.Index, items []*library.Item) {
	q := r.URL.Query()
	title := q.Get("title")
	if title == "" {
		title = q.Get("query")
	}
	typ, guid := q.Get("type"), q.Get("guid")
	out := make([]*library.Item, 0, len(items))
	for _, i := range items {
		if kind(i) == "" || typ != "" && typeNum(i) != typ || title != "" && !strings.Contains(strings.ToLower(i.Name), strings.ToLower(title)) {
			continue
		}
		if guid != "" {
			ok := false
			for k, v := range i.Providers {
				if strings.EqualFold(strings.ToLower(k)+"://"+v, guid) {
					ok = true
				}
			}
			if !ok {
				continue
			}
		}
		out = append(out, i)
	}
	sort.Slice(out, func(a, b int) bool {
		u, v := out[a], out[b]
		if u.SeasonNumber != v.SeasonNumber {
			return u.SeasonNumber < v.SeasonNumber
		}
		if u.Number != v.Number {
			return u.Number < v.Number
		}
		if u.Name != v.Name {
			return u.Name < v.Name
		}
		return u.ID < v.ID
	})
	if strings.HasPrefix(q.Get("sort"), "title:") && strings.HasSuffix(q.Get("sort"), ":desc") {
		for a, b := 0, len(out)-1; a < b; a, b = a+1, b-1 {
			out[a], out[b] = out[b], out[a]
		}
	}
	total := len(out)
	start := min(total, number(q.Get("X-Plex-Container-Start"), number(r.Header.Get("X-Plex-Container-Start"), 0)))
	limit := number(q.Get("X-Plex-Container-Size"), number(r.Header.Get("X-Plex-Container-Size"), number(q.Get("limit"), total)))
	end := start + min(limit, total-start)
	md := []M{}
	for _, i := range out[start:end] {
		md = append(md, metadata(x, i))
	}
	write(w, r, M{"size": len(md), "totalSize": total, "offset": start, "Metadata": md})
}
func (s *Adapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.Origin != "" && r.Header.Get("Origin") == s.Origin {
		w.Header().Set("Access-Control-Allow-Origin", s.Origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "X-Plex-Token, X-Plex-Client-Identifier, X-Plex-Product, X-Plex-Version, X-Plex-Device, X-Plex-Platform, X-Plex-Container-Start, X-Plex-Container-Size, Accept, Range")
		w.Header().Set("Access-Control-Expose-Headers", "Content-Range, Accept-Ranges, Content-Length")
	}
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "Method not allowed", 405)
		return
	}
	p := strings.Trim(r.URL.Path, "/")
	if p == "identity" {
		write(w, r, s.identity())
		return
	}
	token := r.Header.Get("X-Plex-Token")
	if token == "" {
		token = r.URL.Query().Get("X-Plex-Token")
	}
	if s.Token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.Token)) != 1 {
		http.Error(w, "Unauthorized", 401)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if p == "" {
		write(w, r, s.identity())
		return
	}
	x := s.Store.Load()
	if x == nil || x.Items == nil {
		http.Error(w, "Library not ready", 503)
		return
	}
	a := strings.Split(p, "/")
	if p == "library/sections" {
		dirs := []M{}
		for _, i := range x.Views {
			typ := "show"
			if i.Path == "movies" {
				typ = "movie"
			}
			dirs = append(dirs, M{"key": i.ID, "title": i.Name, "type": typ})
		}
		m := s.identity()
		m["size"] = len(dirs)
		m["Directory"] = dirs
		write(w, r, m)
		return
	}
	if p == "library/all" || p == "search" {
		items := []*library.Item{}
		for _, i := range x.Items {
			items = append(items, i)
		}
		s.list(w, r, x, items)
		return
	}
	if len(a) == 4 && a[0] == "library" && a[1] == "sections" {
		v := x.Items[a[2]]
		if v != nil && v.Type == "CollectionFolder" {
			items := []*library.Item{}
			switch a[3] {
			case "collections":
				s.list(w, r, x, items)
				return
			case "all":
				for _, i := range x.Items {
					if i.Parent == v.ID || (r.URL.Query().Get("type") != "" && section(x, i) == v.ID && kind(i) != "") {
						items = append(items, i)
					}
				}
				s.list(w, r, x, items)
				return
			}
		}
	}
	if len(a) >= 3 && a[0] == "library" && a[1] == "metadata" {
		i := x.Items[a[2]]
		if i != nil && kind(i) != "" {
			if len(a) == 3 {
				write(w, r, M{"size": 1, "totalSize": 1, "Metadata": []M{metadata(x, i)}})
				return
			}
			if len(a) == 4 {
				switch a[3] {
				case "thumb":
					streaming.Serve(w, r, i.Primary)
					return
				case "art":
					streaming.Serve(w, r, i.Backdrop)
					return
				case "children", "allLeaves":
					items := []*library.Item{}
					for _, j := range x.Items {
						if a[3] == "children" && j.Parent == i.ID || a[3] == "allLeaves" && j.Type == "Episode" && (j.Series == i.ID || j.Season == i.ID) {
							items = append(items, j)
						}
					}
					s.list(w, r, x, items)
					return
				}
			}
		}
	}
	if len(a) == 4 && a[0] == "library" && a[1] == "parts" && (a[3] == "file" || strings.HasPrefix(a[3], "file.")) {
		itemID, partID, ok := strings.Cut(a[2], "-")
		if ok {
			if i := x.Items[itemID]; i != nil {
				for _, f := range i.Files {
					if library.ID(f) == partID {
						streaming.Serve(w, r, f)
						return
					}
				}
			}
		}
	}
	http.NotFound(w, r)
}
func RouteFamily(p string) string {
	p = strings.Trim(p, "/")
	p = strings.TrimPrefix(p, "plex/")
	switch {
	case strings.HasPrefix(p, "library/parts/"):
		return "video"
	case strings.HasSuffix(p, "/thumb") || strings.HasSuffix(p, "/art"):
		return "image"
	case p == "identity":
		return "discovery"
	case strings.HasPrefix(p, "library/") || p == "search":
		return "library"
	}
	return "other"
}
