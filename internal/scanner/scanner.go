package scanner

import (
	"context"
	"directfin/internal/library"
	"directfin/internal/streaming"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var yearRE = regexp.MustCompile(`\b(?:19|20)\d{2}\b`)
var epRE = regexp.MustCompile(`(?i)S(\d{1,3})E(\d{1,4})`)
var idRE = regexp.MustCompile(`(?i)[\[{](tmdb|tvdb|imdb)(?:id)?[-= :]+([a-z0-9]+)[\]}]`)

func num(s string) int { n, _ := strconv.Atoi(s); return n }
func clean(s string) (string, int, map[string]string) {
	p := map[string]string{}
	for _, m := range idRE.FindAllStringSubmatch(s, -1) {
		p[strings.Title(strings.ToLower(m[1]))] = m[2]
	}
	s = idRE.ReplaceAllString(s, "")
	y := 0
	if m := yearRE.FindStringIndex(s); m != nil {
		y = num(s[m[0]:m[1]])
		s = s[:m[0]]
	}
	return strings.Trim(strings.ReplaceAll(s, ".", " "), " -_()[]"), y, p
}
func video(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".mkv", ".mp4", ".m4v", ".avi", ".mov", ".webm", ".ts", ".mpg", ".mpeg":
		return true
	}
	return false
}
func regular(p string) bool { v, e := os.Lstat(p); return e == nil && v.Mode().IsRegular() }
func art(dir string, names ...string) string {
	for _, n := range names {
		p := filepath.Join(dir, n)
		if regular(p) {
			return p
		}
	}
	return ""
}

// Search only known local sidecar names, never URLs or NFO-supplied paths.
func image(dir string, stems ...string) string {
	for _, stem := range stems {
		for _, ext := range []string{".jpg", ".png", ".jpeg", ".webp"} {
			if p := art(dir, stem+ext); p != "" {
				return p
			}
		}
	}
	return ""
}
func metadata(i *library.Item, p string) {
	if !regular(p) {
		return
	}
	f, e := streaming.OpenRegular(p)
	if e != nil {
		return
	}
	defer f.Close()
	var n struct {
		Title string `xml:"title"`
		Year  int    `xml:"year"`
		IDs   []struct {
			Type  string `xml:"type,attr"`
			Value string `xml:",chardata"`
		} `xml:"uniqueid"`
		TMDB string `xml:"tmdbid"`
		IMDB string `xml:"imdbid"`
		TVDB string `xml:"tvdbid"`
	}
	if xml.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&n) != nil {
		return
	}
	if n.Title != "" {
		i.Name = n.Title
	}
	if n.Year > 0 {
		i.Year = n.Year
	}
	for _, v := range n.IDs {
		switch strings.ToLower(v.Type) {
		case "tmdb", "imdb", "tvdb":
			i.Providers[strings.Title(strings.ToLower(v.Type))] = strings.TrimSpace(v.Value)
		}
	}
	for k, v := range map[string]string{"Tmdb": n.TMDB, "Imdb": n.IMDB, "Tvdb": n.TVDB} {
		if v != "" {
			i.Providers[k] = v
		}
	}
}
func Scan(movies, tv string) (*library.Index, error) {
	return ScanContext(context.Background(), movies, tv)
}
func ScanContext(ctx context.Context, movies, tv string) (*library.Index, error) {
	x := &library.Index{Items: map[string]*library.Item{}}
	for _, lib := range []struct{ root, name, kind string }{{movies, "Movies", "movies"}, {tv, "TV Shows", "tvshows"}} {
		root, err := filepath.Abs(lib.root)
		if err != nil {
			return nil, err
		}
		root, err = filepath.EvalSymlinks(root)
		if err != nil {
			return nil, err
		}
		v := &library.Item{ID: library.ID(lib.kind), Name: lib.name, Type: "CollectionFolder", Path: lib.kind}
		x.Views = append(x.Views, v)
		x.Items[v.ID] = v
		e := filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if e != nil {
				return e
			}
			if d.IsDir() || d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() || !video(p) {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			parts := strings.Split(rel, string(os.PathSeparator))
			base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
			dir := filepath.Dir(p)
			if lib.kind == "movies" {
				key := rel
				label := base
				if len(parts) > 1 {
					key = parts[0]
					label = parts[0]
				}
				k := library.ID("movie/" + key)
				i := x.Items[k]
				if i == nil {
					n, y, ids := clean(label)
					i = &library.Item{ID: k, Name: n, Year: y, Providers: ids, Type: "Movie", Parent: v.ID, Path: p, Primary: art(dir, "poster.jpg", "folder.jpg", base+"-poster.jpg", "poster.png"), Backdrop: art(dir, "fanart.jpg", "backdrop.jpg", "fanart.png")}
					if len(parts) > 1 {
						if i.Primary == "" {
							i.Primary = image(dir, "poster", "folder", base+"-poster", "cover", base+"-cover")
						}
						if i.Backdrop == "" {
							i.Backdrop = image(dir, "fanart", "backdrop", base+"-fanart", base+"-backdrop", "background")
						}
					} else {
						// Loose movies share a directory; don't associate another title's generic artwork.
						i.Primary = image(dir, base+"-poster", base+"-cover", base)
						i.Backdrop = image(dir, base+"-fanart", base+"-backdrop")
					}
					metadata(i, art(dir, base+".nfo", "movie.nfo"))
					x.Items[k] = i
				}
				i.Files = append(i.Files, p)
				if i.Sizes == nil {
					i.Sizes = map[string]int64{}
				}
				if st, err := d.Info(); err == nil {
					i.Sizes[p] = st.Size()
					if modified := st.ModTime().UnixNano(); modified > i.Modified {
						i.Modified = modified
					}
				}
				return nil
			}
			if len(parts) < 2 {
				return nil
			}
			m := epRE.FindStringSubmatch(base)
			if m == nil {
				return nil
			}
			sn, en := num(m[1]), num(m[2])
			sid := library.ID("series/" + parts[0])
			s := x.Items[sid]
			sd := filepath.Join(root, parts[0])
			if s == nil {
				n, y, ids := clean(parts[0])
				s = &library.Item{ID: sid, Name: n, Year: y, Providers: ids, Type: "Series", Parent: v.ID, Primary: art(sd, "poster.jpg", "folder.jpg", "poster.png"), Backdrop: art(sd, "fanart.jpg", "backdrop.jpg")}
				if s.Primary == "" {
					s.Primary = image(sd, "poster", "folder", "cover")
				}
				if s.Backdrop == "" {
					s.Backdrop = image(sd, "fanart", "backdrop", "background")
				}
				metadata(s, filepath.Join(sd, "tvshow.nfo"))
				x.Items[sid] = s
			}
			season := library.ID(fmt.Sprintf("%s/%d", sid, sn))
			if x.Items[season] == nil {
				x.Items[season] = &library.Item{ID: season, Name: fmt.Sprintf("Season %d", sn), Type: "Season", Parent: sid, Series: sid, Number: sn, Primary: image(dir, "poster", "folder", "cover")}
			}
			k := library.ID(fmt.Sprintf("%s/%d", season, en))
			i := x.Items[k]
			if i == nil {
				i = &library.Item{ID: k, Name: fmt.Sprintf("Episode %d", en), Type: "Episode", Parent: season, Series: sid, Season: season, Number: en, SeasonNumber: sn, Path: p, Providers: map[string]string{}, Primary: art(dir, base+"-thumb.jpg", base+".jpg")}
				if i.Primary == "" {
					i.Primary = image(dir, base+"-thumb", base+"-poster", base)
				}
				metadata(i, filepath.Join(dir, base+".nfo"))
				x.Items[k] = i
			}
			i.Files = append(i.Files, p)
			if i.Sizes == nil {
				i.Sizes = map[string]int64{}
			}
			if st, err := d.Info(); err == nil {
				i.Sizes[p] = st.Size()
				if modified := st.ModTime().UnixNano(); modified > i.Modified {
					i.Modified = modified
				}
			}
			return nil
		})
		if e != nil {
			return nil, e
		}
	}
	return x, nil
}
