package musiccatalog

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"
)

func TestProviderDetails(t *testing.T) {
	p := NewProvider()
	origin, _ := url.Parse("https://catalog.example")
	u, _ := Endpoint(origin, "/v1/artist", url.Values{"id": {"UCabcdefghijklmnopqrstuv"}})
	data := []byte(`{"artist":{"id":"UCabcdefghijklmnopqrstuv","name":"Artist"},"albums":[]}`)
	resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json; charset=utf-8"}}}
	for _, bad := range [][]byte{[]byte(`{"artist":{"id":"different","name":"Artist"}}`), []byte(`{"error":"bad"}`), []byte(`{`)} {
		p.RememberDetail(u, resp, bad)
		if _, ok := p.Detail(u, 1024); ok {
			t.Fatal("bad detail cached")
		}
	}
	resp.StatusCode = 503
	p.RememberDetail(u, resp, data)
	if _, ok := p.Detail(u, 1024); ok {
		t.Fatal("failure cached")
	}
	resp.StatusCode = 200
	resp.Header.Set("Retry-After", "3")
	p.RememberDetail(u, resp, data)
	if _, ok := p.Detail(u, 1024); ok {
		t.Fatal("retry cached")
	}
	resp.Header.Del("Retry-After")
	resp.Header.Set("Content-Type", "text/plain")
	p.RememberDetail(u, resp, data)
	if _, ok := p.Detail(u, 1024); ok {
		t.Fatal("wrong MIME cached")
	}
	resp.Header.Set("Content-Type", "application/json")
	p.RememberDetail(u, resp, data)
	data[0] = 'x'
	got, ok := p.Detail(u, 1024)
	if !ok || got[0] != '{' {
		t.Fatal("input aliased")
	}
	got[0] = 'x'
	got, ok = p.Detail(u, 1024)
	if !ok || got[0] != '{' {
		t.Fatal("output aliased")
	}
	if _, ok := p.Detail(u, 1); ok {
		t.Fatal("caller size limit bypassed")
	}
	other := *u
	other.Host = "other.example"
	if _, ok := p.Detail(&other, 1024); ok {
		t.Fatal("origin crossed")
	}
	for _, path := range []string{"/v1/search", "/v1/radio", "/v1/lyrics"} {
		other = *u
		other.Path = path
		p.RememberDetail(&other, resp, got)
		if _, ok := p.Detail(&other, 1024); ok {
			t.Fatal("unexpected operation cached")
		}
	}
	k, _, _ := detailKey(u)
	v := p.details.entries[k]
	v.expires = time.Now().Add(-time.Second)
	p.details.entries[k] = v
	if _, ok := p.Detail(u, 1024); ok {
		t.Fatal("expired detail served")
	}
	var disabled *Provider
	disabled.RememberDetail(u, resp, got)
	if _, ok := disabled.Detail(u, 1024); ok {
		t.Fatal("nil provider")
	}
}
func TestProviderArtworkBoundsAndConcurrency(t *testing.T) {
	p := NewProvider()
	const raw = "https://lh3.googleusercontent.com/image"
	data := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 1<<20)...)
	p.RememberArtwork(raw, "image/jpeg", data)
	if _, _, ok := p.Artwork(raw, 4<<20); ok {
		t.Fatal("bad signature accepted")
	}
	p.RememberArtwork("https://evil.example/a", "image/png", data)
	if _, _, ok := p.Artwork("https://evil.example/a", 4<<20); ok {
		t.Fatal("untrusted image")
	}
	p.RememberArtwork(raw, "image/png", data)
	got, mime, ok := p.Artwork(raw, 4<<20)
	if !ok || mime != "image/png" || !bytes.Equal(data, got) {
		t.Fatal("image miss")
	}
	got[0] = 0
	if v, _, _ := p.Artwork(raw, 4<<20); v[0] != 0x89 {
		t.Fatal("image aliased")
	}
	if _, _, ok := p.Artwork(raw, 1024); ok {
		t.Fatal("caller image limit bypassed")
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := fmt.Sprintf("https://lh3.googleusercontent.com/%d", i)
			p.RememberArtwork(key, "image/png", data)
			p.Artwork(key, 4<<20)
		}(i)
	}
	wg.Wait()
	if p.images.bytes > imageBudget || len(p.images.entries) > entryLimit {
		t.Fatal("image budget exceeded")
	}
}
func TestResponseCacheBounds(t *testing.T) {
	var c responseCache
	now := time.Now()
	for i := 0; i < 200; i++ {
		c.put(fmt.Sprint(i), entry{data: make([]byte, 1024), expires: now.Add(time.Duration(i+1) * time.Second)}, 4096, now)
	}
	if c.bytes > 4096 || len(c.entries) > 4 {
		t.Fatal("budget exceeded")
	}
	for i := 0; i < 200; i++ {
		c.put(fmt.Sprint(i), entry{data: []byte{1}, expires: now.Add(time.Duration(i+1) * time.Second)}, 4096, now)
	}
	if len(c.entries) > entryLimit {
		t.Fatal("entry cap exceeded")
	}
}
