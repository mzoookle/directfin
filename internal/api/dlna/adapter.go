// Package dlna provides a small read-only UPnP AV MediaServer.
package dlna

import (
	"directfin/internal/library"
	"directfin/internal/streaming"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const Device = "urn:schemas-upnp-org:device:MediaServer:1"
const Content = "urn:schemas-upnp-org:service:ContentDirectory:1"
const Connection = "urn:schemas-upnp-org:service:ConnectionManager:1"
const Soap = "http://schemas.xmlsoap.org/soap/envelope/"

type Adapter struct {
	Store      *library.Store
	Base, UUID string
	Networks   []*net.IPNet
	UpdateID   func() uint64
}

func (a *Adapter) allowed(ip net.IP) bool {
	for _, n := range a.Networks {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
func esc(s string) string           { var b strings.Builder; xml.EscapeText(&b, []byte(s)); return b.String() }
func (a *Adapter) location() string { return a.Base + "/dlna/device.xml" }
func (a *Adapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil || !a.allowed(net.ParseIP(host)) {
		http.Error(w, "Forbidden", 403)
		return
	}
	// Never trust X-Forwarded-For; deploy on a dedicated LAN listener, not a reverse proxy.
	p := r.URL.Path
	if strings.HasPrefix(p, "/dlna/media/") || strings.HasPrefix(p, "/dlna/art/") {
		if r.Method != "GET" && r.Method != "HEAD" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		x := a.Store.Load()
		if x == nil || x.Items == nil {
			http.Error(w, "Not ready", 503)
			return
		}
		parts := strings.Split(strings.TrimPrefix(p, "/dlna/"), "/")
		if len(parts) != 3 {
			http.NotFound(w, r)
			return
		}
		i := x.Items[parts[1]]
		if i == nil {
			http.NotFound(w, r)
			return
		}
		if parts[0] == "art" {
			if parts[2] == "primary" {
				streaming.Serve(w, r, i.Primary)
				return
			}
			http.NotFound(w, r)
			return
		}
		for _, f := range i.Files {
			if library.ID(f) == parts[2] {
				w.Header().Set("transferMode.dlna.org", "Streaming")
				w.Header().Set("contentFeatures.dlna.org", "DLNA.ORG_OP=01;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=01700000000000000000000000000000")
				streaming.Serve(w, r, f)
				return
			}
		}
		http.NotFound(w, r)
		return
	}
	switch p {
	case "/dlna/device.xml", "/dlna/content.xml", "/dlna/connection.xml":
		if r.Method != "GET" && r.Method != "HEAD" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		if p == "/dlna/device.xml" {
			fmt.Fprint(w, a.description())
		} else if p == "/dlna/content.xml" {
			fmt.Fprint(w, scpd(contentActions, contentVariables))
		} else {
			fmt.Fprint(w, scpd(connectionActions, connectionVariables))
		}
		return
	case "/dlna/content/control", "/dlna/connection/control":
		if r.Method != "POST" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		a.control(w, r)
		return
	default:
		http.NotFound(w, r)
	}
}
func (a *Adapter) description() string {
	return `<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><specVersion><major>1</major><minor>0</minor></specVersion><device><deviceType>` + Device + `</deviceType><friendlyName>Directfin</friendlyName><manufacturer>Directfin</manufacturer><modelName>Directfin MediaServer</modelName><UDN>uuid:` + esc(a.UUID) + `</UDN><serviceList>` + service(Content, "ContentDirectory", "content") + service(Connection, "ConnectionManager", "connection") + `</serviceList></device></root>`
}
func service(t, id, path string) string {
	return `<service><serviceType>` + t + `</serviceType><serviceId>urn:upnp-org:serviceId:` + id + `</serviceId><SCPDURL>/dlna/` + path + `.xml</SCPDURL><controlURL>/dlna/` + path + `/control</controlURL><eventSubURL>/dlna/` + path + `/event</eventSubURL></service>`
}

// Parse only bounded SOAP documents, accepting exactly one action in the SOAP body.
type action struct {
	XMLName xml.Name
	Args    []arg `xml:",any"`
}
type arg struct {
	XMLName xml.Name
	Value   string `xml:",chardata"`
}
type envelope struct {
	XMLName xml.Name `xml:"http://schemas.xmlsoap.org/soap/envelope/ Envelope"`
	Body    struct {
		Actions []action `xml:",any"`
	} `xml:"http://schemas.xmlsoap.org/soap/envelope/ Body"`
}

func fault(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.WriteHeader(500)
	fmt.Fprintf(w, `<?xml version="1.0"?><s:Envelope xmlns:s="%s"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnPError</faultstring><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>%d</errorCode><errorDescription>%s</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`, Soap, code, esc(msg))
}
func (a *Adapter) control(w http.ResponseWriter, r *http.Request) {
	body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if e != nil {
		fault(w, 402, "Invalid Args")
		return
	}
	var env envelope
	if xml.Unmarshal(body, &env) != nil || len(env.Body.Actions) != 1 {
		fault(w, 402, "Invalid Args")
		return
	}
	ac := env.Body.Actions[0]
	kind := Content
	if r.URL.Path == "/dlna/connection/control" {
		kind = Connection
	}
	if ac.XMLName.Space != kind || strings.Trim(r.Header.Get("SOAPACTION"), `"`) != kind+"#"+ac.XMLName.Local {
		fault(w, 401, "Invalid Action")
		return
	}
	args := map[string]string{}
	for _, v := range ac.Args {
		args[v.XMLName.Local] = v.Value
	}
	var out string
	update := uint64(0)
	if a.UpdateID != nil {
		update = a.UpdateID()
	}
	switch kind + "#" + ac.XMLName.Local {
	case Content + "#Browse":
		x := a.Store.Load()
		if x == nil || x.Items == nil {
			fault(w, 720, "Cannot process request")
			return
		}
		id := args["ObjectID"]
		flag := args["BrowseFlag"]
		start, e1 := strconv.Atoi(args["StartingIndex"])
		count, e2 := strconv.Atoi(args["RequestedCount"])
		if e1 != nil || e2 != nil || start < 0 || count < 0 {
			fault(w, 402, "Invalid Args")
			return
		}
		if args["SortCriteria"] != "" && args["SortCriteria"] != "+dc:title" && args["SortCriteria"] != "-dc:title" {
			fault(w, 709, "Unsupported sort criteria")
			return
		}
		rows, ok := browse(x, id, flag)
		if !ok {
			fault(w, 701, "No such object")
			return
		}
		if flag == "BrowseDirectChildren" {
			sort.Slice(rows, func(i, j int) bool {
				a, b := strings.ToLower(rows[i].title), strings.ToLower(rows[j].title)
				if a == b {
					return rows[i].id < rows[j].id
				}
				if args["SortCriteria"] == "-dc:title" {
					return a > b
				}
				return a < b
			})
		} else {
			start = 0
			count = 1
		}
		total := len(rows)
		if start > total {
			start = total
		}
		end := total
		if count > 0 && count < end-start {
			end = start + count
		}
		var b strings.Builder
		b.WriteString(`<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/">`)
		for _, row := range rows[start:end] {
			a.didl(&b, row)
		}
		b.WriteString(`</DIDL-Lite>`)
		out = fmt.Sprintf("<Result>%s</Result><NumberReturned>%d</NumberReturned><TotalMatches>%d</TotalMatches><UpdateID>%d</UpdateID>", esc(b.String()), end-start, total, uint32(update))
	case Content + "#GetSearchCapabilities":
		out = "<SearchCaps></SearchCaps>"
	case Content + "#GetSortCapabilities":
		out = "<SortCaps>dc:title</SortCaps>"
	case Content + "#GetSystemUpdateID":
		out = fmt.Sprintf("<Id>%d</Id>", uint32(update))
	case Connection + "#GetProtocolInfo":
		out = "<Source>http-get:*:video/mp4:*,http-get:*:video/x-matroska:*,http-get:*:video/mpeg:*,http-get:*:video/mp2t:*,http-get:*:video/webm:*,http-get:*:video/x-msvideo:*</Source><Sink></Sink>"
	case Connection + "#GetCurrentConnectionIDs":
		out = "<ConnectionIDs>0</ConnectionIDs>"
	case Connection + "#GetCurrentConnectionInfo":
		if args["ConnectionID"] != "0" {
			fault(w, 706, "No such connection")
			return
		}
		out = "<RcsID>-1</RcsID><AVTransportID>-1</AVTransportID><ProtocolInfo></ProtocolInfo><PeerConnectionManager></PeerConnectionManager><PeerConnectionID>-1</PeerConnectionID><Direction>Output</Direction><Status>OK</Status>"
	default:
		fault(w, 401, "Invalid Action")
		return
	}
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	fmt.Fprintf(w, `<?xml version="1.0"?><s:Envelope xmlns:s="%s" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:%sResponse xmlns:u="%s">%s</u:%sResponse></s:Body></s:Envelope>`, Soap, ac.XMLName.Local, kind, out, ac.XMLName.Local)
}

type row struct {
	id, parent, title string
	item              *library.Item
	folder            bool
	file              string
}

func asRows(i *library.Item) []row {
	if len(i.Files) == 0 {
		return []row{{i.ID, i.Parent, i.Name, i, true, ""}}
	}
	out := make([]row, 0, len(i.Files))
	for _, f := range i.Files {
		title := i.Name
		if len(i.Files) > 1 {
			title += " — " + filepath.Base(f)
		}
		out = append(out, row{i.ID + ":" + library.ID(f), i.Parent, title, i, false, f})
	}
	return out
}
func browse(x *library.Index, id, flag string) ([]row, bool) {
	if flag != "BrowseMetadata" && flag != "BrowseDirectChildren" {
		return nil, false
	}
	if id == "0" {
		if flag == "BrowseMetadata" {
			return []row{{"0", "-1", "Directfin", nil, true, ""}}, true
		}
		out := []row{}
		for _, i := range x.Views {
			out = append(out, row{i.ID, "0", i.Name, i, true, ""})
		}
		return out, true
	}
	itemID, _, version := strings.Cut(id, ":")
	i := x.Items[itemID]
	if i == nil {
		for _, v := range x.Views {
			if v.ID == itemID {
				i = v
				break
			}
		}
	}
	if i == nil {
		return nil, false
	}
	if flag == "BrowseMetadata" {
		for _, r := range asRows(i) {
			if r.id == id {
				if r.parent == "" {
					r.parent = "0"
				}
				return []row{r}, true
			}
		}
		return nil, false
	}
	if version || len(i.Files) > 0 {
		return nil, false
	}
	out := []row{}
	for _, c := range x.Items {
		if c.Parent == id {
			out = append(out, asRows(c)...)
		}
	}
	return out, true
}
func (a *Adapter) didl(b *strings.Builder, r row) {
	tag, cls := "item", "object.item.videoItem"
	if r.folder {
		tag, cls = "container", "object.container.storageFolder"
	}
	fmt.Fprintf(b, `<%s id="%s" parentID="%s" restricted="1"><dc:title>%s</dc:title><upnp:class>%s</upnp:class>`, tag, esc(r.id), esc(r.parent), esc(r.title), cls)
	if r.item != nil && r.item.Primary != "" {
		fmt.Fprintf(b, "<upnp:albumArtURI>%s</upnp:albumArtURI>", esc(a.Base+"/dlna/art/"+r.item.ID+"/primary"))
	}
	if !r.folder {
		fmt.Fprintf(b, `<res protocolInfo="http-get:*:%s:DLNA.ORG_OP=01;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=01700000000000000000000000000000" size="%d">%s</res>`, esc(streaming.MIME(r.file)), r.item.Sizes[r.file], esc(a.Base+"/dlna/media/"+r.item.ID+"/"+library.ID(r.file)))
	}
	fmt.Fprintf(b, "</%s>", tag)
}
