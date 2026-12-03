package scanner

import (
	"bytes"
	"directfin/internal/library"
	"encoding/binary"
	"io"
	"net/http"
	"os"
)

// Record a bounded, contiguous raster image, never a linked image or a decoded blob.
const maxPicture = 16 << 20

func picture(f *os.File, t *library.Track, offset, length int64, kind uint32) {
	if length < 8 || length > maxPicture || offset < 0 || offset > t.Size || length > t.Size-offset {
		return
	}
	// Front cover first, then generic/other, then back cover. Ignore icons and unrelated art.
	rank := uint8(0)
	switch kind {
	case 3:
		rank = 3
	case 0:
		rank = 2
	case 4:
		rank = 1
	default:
		return
	}
	if rank <= t.Picture.Rank {
		return
	}
	var b [512]byte
	n, _ := f.ReadAt(b[:min(length, int64(len(b)))], offset)
	mime := http.DetectContentType(b[:n])
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
	default:
		return
	}
	t.Picture = library.Picture{Offset: offset, Length: length, MIME: mime, Rank: rank}
}

func apic(f *os.File, t *library.Track, offset, length int64) {
	// The frame header/description is bounded. Read only the prefix, not the image.
	if length < 5 || length > maxPicture+65536 {
		return
	}
	b := make([]byte, min(length, 4096))
	if _, e := f.ReadAt(b, offset); e != nil {
		return
	}
	enc := b[0]
	if enc > 3 {
		return
	}
	i := bytes.IndexByte(b[1:], 0)
	if i < 0 {
		return
	}
	mime := string(b[1 : 1+i])
	if mime == "-->" {
		return
	}
	p := i + 2
	if p >= len(b) {
		return
	}
	kind := uint32(b[p])
	p++
	if enc == 1 || enc == 2 {
		for ; p+1 < len(b); p += 2 {
			if b[p] == 0 && b[p+1] == 0 {
				p += 2
				picture(f, t, offset+int64(p), length-int64(p), kind)
				return
			}
		}
	} else if i := bytes.IndexByte(b[p:], 0); i >= 0 {
		p += i + 1
		picture(f, t, offset+int64(p), length-int64(p), kind)
	}
}

func flacPicture(f *os.File, t *library.Track, offset, length int64) {
	if length < 32 || offset < 0 || offset > t.Size || length > t.Size-offset {
		return
	}
	r := io.NewSectionReader(f, offset, length)
	read := func() (uint32, bool) { var x uint32; e := binary.Read(r, binary.BigEndian, &x); return x, e == nil }
	kind, ok := read()
	if !ok {
		return
	}
	ml, ok := read()
	if !ok || ml > 256 {
		return
	}
	mime := make([]byte, ml)
	if _, e := io.ReadFull(r, mime); e != nil || string(mime) == "-->" {
		return
	}
	dl, ok := read()
	if !ok || int64(dl) > length {
		return
	}
	pos, e := r.Seek(int64(dl)+16, io.SeekCurrent)
	if e != nil || pos > length-4 {
		return
	}
	size, ok := read()
	if !ok || int64(size) != length-pos-4 {
		return
	}
	picture(f, t, offset+pos+4, int64(size), kind)
}
