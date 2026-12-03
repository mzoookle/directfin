package dlna

import (
	"context"
	"directfin/internal/buildinfo"
	"fmt"
	"net"
	"strings"
	"time"
)

var group = &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}

func (a *Adapter) Listen(iface string) (*net.UDPConn, error) {
	var i *net.Interface
	var e error
	if iface != "" {
		i, e = net.InterfaceByName(iface)
		if e != nil {
			return nil, e
		}
	}
	return net.ListenMulticastUDP("udp4", i, group)
}
func (a *Adapter) responses(data string) []string {
	lines := strings.Split(strings.ReplaceAll(data, "\r\n", "\n"), "\n")
	if len(lines) == 0 || !strings.EqualFold(strings.TrimSpace(lines[0]), "M-SEARCH * HTTP/1.1") {
		return nil
	}
	h := map[string]string{}
	for _, l := range lines[1:] {
		k, v, ok := strings.Cut(l, ":")
		if ok {
			h[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	if !strings.EqualFold(h["man"], `"ssdp:discover"`) {
		return nil
	}
	id := "uuid:" + a.UUID
	var out []string
	for _, st := range []string{"upnp:rootdevice", id, Device, Content, Connection} {
		if h["st"] != "ssdp:all" && !strings.EqualFold(h["st"], st) {
			continue
		}
		usn := id
		if st != id {
			usn += "::" + st
		}
		out = append(out, fmt.Sprintf("HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=120\r\nDATE: %s\r\nEXT:\r\nLOCATION: %s\r\nSERVER: Linux UPnP/1.0 Directfin/%s\r\nST: %s\r\nUSN: %s\r\n\r\n", time.Now().UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT"), a.location(), buildinfo.Version, st, usn))
	}
	return out
}

// Active SSDP discovery only. One bounded loop, closed on context cancellation.
func (a *Adapter) Discover(ctx context.Context, c *net.UDPConn) error {
	defer c.Close()
	buf := make([]byte, 4096)
	window := time.Now()
	sent := 0
	for {
		if ctx.Err() != nil {
			return nil
		}
		c.SetReadDeadline(time.Now().Add(time.Second))
		n, peer, e := c.ReadFromUDP(buf)
		if e != nil {
			if ne, ok := e.(net.Error); ok && ne.Timeout() {
				continue
			}
			if ctx.Err() != nil {
				return nil
			}
			return e
		}
		if !a.allowed(peer.IP) {
			continue
		}
		if time.Since(window) >= time.Second {
			window = time.Now()
			sent = 0
		}
		for _, response := range a.responses(string(buf[:n])) {
			if sent >= 40 {
				break
			}
			c.WriteToUDP([]byte(response), peer)
			sent++
		}
	}
}
