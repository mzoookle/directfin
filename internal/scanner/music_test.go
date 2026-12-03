package scanner

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMP3TagsAndRefresh(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Artist", "Album")
	if e := os.MkdirAll(dir, 0755); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(dir, "01 - Fallback.mp3")
	write := func(title string) {
		t.Helper()
		var frames []byte
		for _, pair := range [][2]string{{"TIT2", title}, {"TPE1", "Singer"}, {"TPE2", "Album Artist"}, {"TALB", "Record"}, {"TRCK", "2/10"}} {
			b := append([]byte{3}, []byte(pair[1])...)
			frames = append(frames, []byte(pair[0])...)
			frames = binary.BigEndian.AppendUint32(frames, uint32(len(b)))
			frames = append(frames, 0, 0)
			frames = append(frames, b...)
		}
		n := len(frames)
		data := append([]byte{'I', 'D', '3', 3, 0, 0, byte(n >> 21 & 127), byte(n >> 14 & 127), byte(n >> 7 & 127), byte(n & 127)}, frames...)
		for i := 0; i < 100; i++ {
			frame := make([]byte, 417)
			copy(frame, []byte{0xff, 0xfb, 0x90, 0x00})
			data = append(data, frame...)
		}
		if e := os.WriteFile(p, data, 0644); e != nil {
			t.Fatal(e)
		}
	}
	write("Original")
	x, e := ScanMusic(context.Background(), root, nil)
	if e != nil {
		t.Fatal(e)
	}
	id := ""
	for k, v := range x.Tracks {
		id = k
		if v.Title != "Original" || v.AlbumArtist != "Album Artist" || v.Album != "Record" || v.Number != 2 || v.Duration != 2 {
			t.Fatalf("bad tags %+v", v)
		}
	}
	if id == "" {
		t.Fatal("no tracks")
	}
	y, e := ScanMusic(context.Background(), root, x)
	if e != nil || y.Tracks[id].Title != "Original" {
		t.Fatal("unchanged scan", e)
	}
	write("Updated")
	now := time.Now().Add(time.Second)
	if e := os.Chtimes(p, now, now); e != nil {
		t.Fatal(e)
	}
	z, e := ScanMusic(context.Background(), root, y)
	if e != nil || z.Tracks[id].Title != "Updated" {
		t.Fatal("updated scan", e)
	}
	if e = os.Remove(p); e != nil {
		t.Fatal(e)
	}
	z, e = ScanMusic(context.Background(), root, z)
	if e != nil || len(z.Tracks) != 0 {
		t.Fatal("deleted track retained", e)
	}
}
