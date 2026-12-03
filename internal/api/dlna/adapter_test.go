package dlna

import (
	"context"
	"directfin/internal/library"
	"encoding/xml"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) (*Adapter, string, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "test.mp4")
	if e := os.WriteFile(p, []byte("0123456789"), 0600); e != nil {
		t.Fatal(e)
	}
	v := &library.Item{ID: "movies", Name: "Movies", Type: "CollectionFolder"}
	i := &library.Item{ID: "movie", Name: "A & B <C>", Type: "Movie", Parent: v.ID, Files: []string{p}, Sizes: map[string]int64{p: 10}}
	store := &library.Store{}
	store.Store(&library.Index{Items: map[string]*library.Item{v.ID: v, i.ID: i}, Views: []*library.Item{v}})
	_, n, _ := net.ParseCIDR("192.168.1.0/24")
	return &Adapter{Store: store, Base: "http://192.168.1.10:8200", UUID: "00000000-0000-0000-0000-000000000001", Networks: []*net.IPNet{n}}, i.ID, library.ID(p)
}
func req(a *Adapter, method, path, body, action, peer string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = peer
	r.Header.Set("SOAPACTION", `"`+action+`"`)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	return w
}
func soap(action, args string) string {
	return `<s:Envelope xmlns:s="` + Soap + `"><s:Body><u:` + action + ` xmlns:u="` + Content + `">` + args + `</u:` + action + `></s:Body></s:Envelope>`
}
func TestBrowseAndRange(t *testing.T) {
	a, id, sid := fixture(t)
	for _, p := range []string{"device.xml", "content.xml", "connection.xml"} {
		w := req(a, "GET", "/dlna/"+p, "", "", "192.168.1.50:1234")
		if w.Code != 200 || xml.Unmarshal(w.Body.Bytes(), new(any)) != nil {
			t.Fatal(p, w.Code, w.Body.String())
		}
	}
	for _, obj := range []string{"0", "movies"} {
		args := "<ObjectID>" + obj + "</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag><Filter>*</Filter><StartingIndex>0</StartingIndex><RequestedCount>10</RequestedCount><SortCriteria></SortCriteria>"
		w := req(a, "POST", "/dlna/content/control", soap("Browse", args), Content+"#Browse", "192.168.1.50:1234")
		if w.Code != 200 || !strings.Contains(w.Body.String(), "<NumberReturned>1</NumberReturned>") {
			t.Fatal(w.Code, w.Body.String())
		}
		if obj == "movies" && !strings.Contains(w.Body.String(), "/dlna/media/"+id+"/"+sid) {
			t.Fatal(w.Body.String())
		}
	}
	r := httptest.NewRequest("GET", "/dlna/media/"+id+"/"+sid, nil)
	r.RemoteAddr = "192.168.1.50:1234"
	r.Header.Set("Range", "bytes=2-4")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 206 || w.Body.String() != "234" {
		t.Fatal(w.Code, w.Body.String())
	}
	r.RemoteAddr = "10.1.1.1:1234"
	r.Header.Set("X-Forwarded-For", "192.168.1.50")
	w = httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	w = req(a, "GET", "/dlna/media/"+id+"/missing", "", "", "192.168.1.50:1234")
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}
func TestDiscovery(t *testing.T) {
	a, _, _ := fixture(t)
	m := "M-SEARCH * HTTP/1.1\r\nMAN: \"ssdp:discover\"\r\nST: "
	r := a.responses(m + Device + "\r\n\r\n")
	if len(r) != 1 || !strings.Contains(r[0], a.location()) {
		t.Fatal(r)
	}
	if len(a.responses(m+"ssdp:all\r\n\r\n")) != 5 || len(a.responses(m+"evil\r\n\r\n")) != 0 {
		t.Fatal("bad targets")
	}
	// Exercise the UDP loop on loopback, without depending on multicast routing in CI.
	_, n, _ := net.ParseCIDR("127.0.0.0/8")
	a.Networks = []*net.IPNet{n}
	c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if e != nil {
		t.Fatal(e)
	}
	peer, e := net.DialUDP("udp4", nil, c.LocalAddr().(*net.UDPAddr))
	if e != nil {
		t.Fatal(e)
	}
	defer peer.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.Discover(ctx, c) }()
	peer.SetDeadline(time.Now().Add(time.Second))
	peer.Write([]byte(m + Device + "\r\n\r\n"))
	b := make([]byte, 2048)
	k, e := peer.Read(b)
	if e != nil || !strings.Contains(string(b[:k]), a.location()) {
		t.Fatal(e, string(b[:k]))
	}
	cancel()
	c.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("discovery did not stop")
	}
}

var _ http.Handler = (*Adapter)(nil)
