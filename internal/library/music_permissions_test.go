package library

import "testing"

func TestMusicPermissionViews(t *testing.T) {
	x := &Index{Music: &Music{Tracks: map[string]*Track{"track": {ID: "track"}}, Albums: map[string]*Album{"album": {ID: "album"}}, Artists: map[string]*Artist{"artist": {ID: "artist"}}}}
	if MusicView(x, true) != x.Music {
		t.Fatal("allowed index not shared")
	}
	m := MusicView(x, false)
	if m == nil || len(m.Tracks)+len(m.Albums)+len(m.Artists) != 0 {
		t.Fatal("forbidden index leaked")
	}
	if len(x.Music.Tracks) != 1 || len(x.Music.Albums) != 1 || len(x.Music.Artists) != 1 {
		t.Fatal("source mutated")
	}
	for _, allowed := range []bool{false, true} {
		if MusicView(nil, allowed) != nil || MusicView(&Index{}, allowed) != nil {
			t.Fatal("readiness lost")
		}
	}
}
