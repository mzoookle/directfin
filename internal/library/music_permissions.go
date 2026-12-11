package library

// MusicView returns a read-only view for a single authenticated request. An
// empty index (rather than the original local index) is essential for remote
// catalog matching, radio recommendations and lyrics fallback. Keep nil while
// scanning so permission filtering cannot accidentally signal readiness.
func MusicView(x *Index, local bool) *Music {
	if x == nil || x.Music == nil {
		return nil
	}
	if local {
		return x.Music
	}
	return &Music{}
}
