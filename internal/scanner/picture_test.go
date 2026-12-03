package scanner

import (
	"bytes"
	"context"
	"encoding/binary"
	stdimage "image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestEmbeddedMP3AndDiscGrouping(t *testing.T) {
	root := t.TempDir()
	var b bytes.Buffer
	if e := png.Encode(&b, stdimage.NewRGBA(stdimage.Rect(0, 0, 2, 2))); e != nil {
		t.Fatal(e)
	}
	art := b.Bytes()
	for i, disc := range []string{"CD1", "Disc 2"} {
		dir := filepath.Join(root, "Band", "Record", disc)
		if e := os.MkdirAll(dir, 0755); e != nil {
			t.Fatal(e)
		}
		version := byte(3 + i)
		var frames []byte
		add := func(k string, b []byte) {
			n := len(b)
			frames = append(frames, k...)
			if version == 3 {
				frames = binary.BigEndian.AppendUint32(frames, uint32(n))
			} else {
				frames = append(frames, byte(n>>21&127), byte(n>>14&127), byte(n>>7&127), byte(n&127))
			}
			frames = append(frames, 0, 0)
			frames = append(frames, b...)
		}
		add("TIT2", append([]byte{3}, []byte(disc)...))
		add("TCMP", []byte{0, '1'})
		add("APIC", append([]byte("\x00image/png\x00\x04\x00"), art...))
		add("APIC", append([]byte("\x01image/png\x00\x03\xff\xfeA\x00\x00\x00"), art...))
		n := len(frames)
		data := append([]byte{'I', 'D', '3', version, 0, 0, byte(n >> 21 & 127), byte(n >> 14 & 127), byte(n >> 7 & 127), byte(n & 127)}, frames...)
		if e := os.WriteFile(filepath.Join(dir, "01 - Song.mp3"), data, 0644); e != nil {
			t.Fatal(e)
		}
	}
	m, e := ScanMusic(context.Background(), root, nil)
	if e != nil {
		t.Fatal(e)
	}
	if len(m.Albums) != 1 || len(m.Tracks) != 2 {
		t.Fatal("wrong grouping")
	}
	for _, a := range m.Albums {
		if a.Artist != "Various Artists" || a.Name != "Record" || a.Tracks[0].Disc != 1 || a.Tracks[1].Disc != 2 || a.PictureTrack == nil {
			t.Fatalf("bad album %+v", a)
		}
		for _, tr := range a.Tracks {
			p := tr.Picture
			b, e := os.ReadFile(tr.Path)
			if e != nil || p.Rank != 3 || p.MIME != "image/png" || !bytes.Equal(b[p.Offset:p.Offset+p.Length], art) {
				t.Fatalf("bad image %+v", p)
			}
		}
	}
	n, e := ScanMusic(context.Background(), root, m)
	if e != nil {
		t.Fatal(e)
	}
	for id, tr := range n.Tracks {
		if tr.Picture != m.Tracks[id].Picture {
			t.Fatal("picture lost on rescan")
		}
	}
}
func TestMalformedPictures(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "bad.flac")
	b := []byte("fLaC\x86\x00\x00\x20")
	b = append(b, make([]byte, 32)...)
	binary.BigEndian.PutUint32(b[12:16], 0xffffffff)
	if e := os.WriteFile(p, b, 0644); e != nil {
		t.Fatal(e)
	}
	m, e := ScanMusic(context.Background(), root, nil)
	if e != nil {
		t.Fatal(e)
	}
	for _, tr := range m.Tracks {
		if tr.Picture.Rank != 0 {
			t.Fatal("malformed image accepted")
		}
	}
}
