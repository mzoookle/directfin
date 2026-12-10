package subsonic

import (
	"context"
	"directfin/internal/library"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestLyricsLRC(t *testing.T) {
	l := parseLyrics("\ufeff[ar:Test]\r\n[00:05.2][00:10.03]First\r\n[00:00.000]Start\r\n[offset:-200]\r\n", "test")
	if !l.Synced || len(l.Lines) != 3 || *l.Lines[0].Start != 0 || *l.Lines[1].Start != 5000 || *l.Lines[2].Start != 9830 {
		t.Fatalf("unexpected parsed lyrics: %+v", l)
	}
	if p := parseLyrics("[00:01]Timed\nPlain", "test"); p.Synced || len(p.Lines) != 2 || p.Lines[0].Value != "Timed" {
		t.Fatalf("mixed lyrics: %+v", p)
	}
	if p := parseLyrics("First\nSecond", "test"); p.Synced || len(p.Lines) != 2 {
		t.Fatal(p)
	}
}
func TestLyricsLocalAndEmbedded(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "song.mp3")
	body := append([]byte{3, 'e', 'n', 'g', 0}, []byte("Original test words")...)
	frame := make([]byte, 10+len(body))
	copy(frame, "USLT")
	binary.BigEndian.PutUint32(frame[4:8], uint32(len(body)))
	copy(frame[10:], body)
	header := []byte{'I', 'D', '3', 3, 0, 0, 0, 0, 0, byte(len(frame))}
	if err := os.WriteFile(path, append(header, frame...), 0600); err != nil {
		t.Fatal(err)
	}
	m := &library.Music{Tracks: map[string]*library.Track{"song": {ID: "song", Path: path}}}
	var p *RemoteMusic
	if l := p.LyricsFor(context.Background(), "song", m); len(l.Lines) != 1 || l.Lines[0].Value != "Original test words" {
		t.Fatal(l)
	}
	if err := os.WriteFile(filepath.Join(dir, "song.lrc"), []byte("[00:00.00]First\n[00:03.00]Second"), 0600); err != nil {
		t.Fatal(err)
	}
	if l := p.LyricsFor(context.Background(), "song", m); !l.Synced || len(l.Lines) != 2 || *l.Lines[1].Start != 3000 {
		t.Fatal(l)
	}
	if l := p.LyricsFor(context.Background(), "../song", m); len(l.Lines) != 0 {
		t.Fatal(l)
	}
}
func TestLyricsVorbis(t *testing.T) {
	var b []byte
	add := func(s string) { b = binary.LittleEndian.AppendUint32(b, uint32(len(s))); b = append(b, s...) }
	add("test")
	b = binary.LittleEndian.AppendUint32(b, 2)
	add("LYRICS=Original text")
	add("SYNCEDLYRICS=[00:01.00]Test")
	if got := vorbisLyrics(b); got != "[00:01.00]Test" {
		t.Fatal(got)
	}
}

func TestLyricsSidecarVariants(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "A track.mp3")
	m := &library.Music{Tracks: map[string]*library.Track{"song": {ID: "song", Path: path}}}
	var p *RemoteMusic
	sample := []byte("[ti:Directfin synchronized lyrics test]\n[ar:Original test fixture]\n[offset:0]\n[00:00.00]The lyric clock is starting now.\n[00:05.00]Five seconds on the player clock.\n[00:10.00]A new line follows as we play.\n[00:15.00]Try seeking back to the beginning.\n[00:20.00]The final line is highlighted here.\n[00:25.00]\n")
	for _, name := range []string{"A track.lrc", "A track.LRC", "A track.mp3.lrc", "A track.mp3.LRC"} {
		candidate := filepath.Join(dir, name)
		if err := os.WriteFile(candidate, sample, 0644); err != nil {
			t.Fatal(err)
		}
		l := p.LyricsFor(context.Background(), "song", m)
		if !l.Synced || len(l.Lines) != 6 || *l.Lines[1].Start != 5000 {
			t.Fatalf("%s: %+v", name, l)
		}
		if err := os.Remove(candidate); err != nil {
			t.Fatal(err)
		}
	}
	if _, reason := boundedFile(filepath.Join(dir, "missing.lrc"), lyricLimit); reason != "missing" {
		t.Fatal(reason)
	}
	if _, reason := boundedFile(dir, lyricLimit); reason != "not_regular" {
		t.Fatal(reason)
	}
	candidate := filepath.Join(dir, "too-large.lrc")
	if err := os.WriteFile(candidate, []byte("long"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, reason := boundedFile(candidate, 2); reason != "too_large" {
		t.Fatal(reason)
	}
	if err := os.Symlink(candidate, filepath.Join(dir, "A track.lrc")); err != nil {
		t.Fatal(err)
	}
	if _, reason := boundedFile(filepath.Join(dir, "A track.lrc"), lyricLimit); reason != "not_regular" {
		t.Fatal(reason)
	}
}
