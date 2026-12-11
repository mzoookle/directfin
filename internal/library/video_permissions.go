package library

import "sync"

// VideoViewCache holds at most four immutable views of the current published
// index, shared by users with the same video permissions. It caches library
// data, not account authorization. Callers must check current permissions on
// every request before selecting a view. Never mutate a returned Store or Index.
type VideoViewCache struct {
	mu     sync.Mutex
	source *Index
	views  [4]*Store
}

// For pins a single snapshot for the entire request (including its metadata
// lookups and file selection). A rescan cannot replace it mid-request.
func (c *VideoViewCache) For(x *Index, movies, tv bool) *Store {
	var key uint8
	if movies {
		key |= 1
	}
	if tv {
		key |= 2
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.source != x {
		c.source = x
		c.views = [4]*Store{}
	}
	if c.views[key] == nil {
		v := &Store{}
		v.Store(filterVideo(x, key))
		c.views[key] = v
	}
	return c.views[key]
}

// Classify only known scanner types and the scanner's exact collection IDs.
// A restricted view must never inherit an unknown item's access category.
func videoCategory(i *Item) uint8 {
	if i == nil {
		return 0
	}
	switch i.Type {
	case "Movie":
		return 1
	case "Series", "Season", "Episode":
		return 2
	case "CollectionFolder":
		if i.Path == "movies" && i.ID == ID("movies") {
			return 1
		}
		if i.Path == "tvshows" && i.ID == ID("tvshows") {
			return 2
		}
	}
	return 0
}

func filterVideo(x *Index, mask uint8) *Index {
	if x == nil || x.Items == nil || mask == 3 {
		return x
	}
	out := &Index{Items: make(map[string]*Item)}
	if mask == 0 {
		return out
	}
	// Validate references as well as the item type. This avoids leaking a
	// forbidden parent/series/season or dereferencing a missing DTO ancestor.
	// A visiting node is pessimistically marked false, so cycles are excluded.
	seen := make(map[string]bool)
	var allowed func(string) bool
	allowed = func(id string) bool {
		if ok, known := seen[id]; known {
			return ok
		}
		seen[id] = false
		i := x.Items[id]
		category := videoCategory(i)
		if category&mask == 0 || i.ID != id {
			return false
		}
		for _, ref := range []string{i.Parent, i.Series, i.Season} {
			if ref != "" && (videoCategory(x.Items[ref]) != category || !allowed(ref)) {
				return false
			}
		}
		seen[id] = true
		return true
	}
	for id, i := range x.Items {
		if allowed(id) {
			out.Items[id] = i
		}
	}
	for _, i := range x.Views {
		if i != nil && out.Items[i.ID] == i {
			out.Views = append(out.Views, i)
		}
	}
	return out
}
