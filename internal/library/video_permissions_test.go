package library

import (
	"sync"
	"testing"
)

func videoPermissionFixture() *Index {
	movies := &Item{ID: ID("movies"), Type: "CollectionFolder", Path: "movies"}
	tv := &Item{ID: ID("tvshows"), Type: "CollectionFolder", Path: "tvshows"}
	m := &Item{ID: "m", Type: "Movie", Parent: movies.ID}
	s := &Item{ID: "s", Type: "Series", Parent: tv.ID}
	season := &Item{ID: "season", Type: "Season", Parent: s.ID, Series: s.ID}
	ep := &Item{ID: "ep", Type: "Episode", Parent: season.ID, Series: s.ID, Season: season.ID}
	x := &Index{Views: []*Item{movies, tv}, Items: map[string]*Item{}}
	for _, i := range []*Item{movies, tv, m, s, season, ep} {
		x.Items[i.ID] = i
	}
	return x
}

func TestVideoPermissionViews(t *testing.T) {
	x := videoPermissionFixture()
	var c VideoViewCache
	for _, tc := range []struct {
		movies, tv   bool
		items, views int
	}{{false, false, 0, 0}, {true, false, 2, 1}, {false, true, 4, 1}, {true, true, 6, 2}} {
		v := c.For(x, tc.movies, tc.tv)
		if len(v.Load().Items) != tc.items || len(v.Load().Views) != tc.views {
			t.Fatalf("wrong view: %+v", tc)
		}
		if (v.Load().Items["m"] != nil) != tc.movies || (v.Load().Items["ep"] != nil) != tc.tv {
			t.Fatal("wrong categories")
		}
		if c.For(x, tc.movies, tc.tv) != v {
			t.Fatal("view not cached")
		}
	}
	if len(x.Items) != 6 || len(x.Views) != 2 {
		t.Fatal("source mutated")
	}
	old := c.For(x, true, false)
	next := videoPermissionFixture()
	delete(next.Items, "m")
	if c.For(next, true, false).Load().Items["m"] != nil || old.Load().Items["m"] == nil {
		t.Fatal("rescan did not pin and replace snapshots")
	}
	if c.For(nil, true, false).Load() != nil || c.For(&Index{}, false, false).Load().Items != nil {
		t.Fatal("readiness lost")
	}
}

func TestVideoPermissionInvalidReferences(t *testing.T) {
	x := videoPermissionFixture()
	for _, i := range []*Item{
		{ID: "unknown", Type: "Other"},
		{ID: "wrong", Type: "Movie", Parent: ID("tvshows")},
		{ID: "orphan", Type: "Episode", Series: "missing"},
		{ID: "cycle1", Type: "Season", Parent: "cycle2"},
		{ID: "cycle2", Type: "Season", Parent: "cycle1"},
		{ID: "cross", Type: "Episode", Series: "m"},
	} {
		x.Items[i.ID] = i
	}
	var c VideoViewCache
	if n := len(c.For(x, true, false).Load().Items); n != 2 {
		t.Fatalf("movie view has %d items", n)
	}
	if n := len(c.For(x, false, true).Load().Items); n != 4 {
		t.Fatalf("TV view has %d items", n)
	}
}

func TestVideoPermissionViewsConcurrent(t *testing.T) {
	x, next := videoPermissionFixture(), videoPermissionFixture()
	var c VideoViewCache
	var wg sync.WaitGroup
	for j := 0; j < 16; j++ {
		wg.Add(1)
		go func(j int) {
			defer wg.Done()
			for n := 0; n < 100; n++ {
				source := x
				if n%2 == 0 {
					source = next
				}
				movies, tv := j&1 != 0, j&2 != 0
				v := c.For(source, movies, tv).Load()
				if (v.Items["m"] != nil) != movies || (v.Items["ep"] != nil) != tv {
					t.Error("cross-account view")
					return
				}
			}
		}(j)
	}
	wg.Wait()
}
