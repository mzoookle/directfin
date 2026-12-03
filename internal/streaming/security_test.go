package streaming

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestAuditSecureOpen(t *testing.T) {
	d := t.TempDir()
	outside := t.TempDir()
	real := filepath.Join(outside, "file.mp4")
	if e := os.WriteFile(real, []byte("test"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(real, filepath.Join(d, "file.mp4")); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(outside, filepath.Join(d, "dir")); e != nil {
		t.Fatal(e)
	}
	if e := syscall.Mkfifo(filepath.Join(d, "fifo.mp4"), 0600); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{filepath.Join(d, "file.mp4"), filepath.Join(d, "dir", "file.mp4"), filepath.Join(d, "fifo.mp4"), d, "relative.mp4"} {
		if f, e := OpenRegular(p); e == nil {
			f.Close()
			t.Fatal("unsafe open accepted", p)
		}
	}
	if f, e := OpenRegular(real); e != nil {
		t.Fatal(e)
	} else {
		f.Close()
	}
}
