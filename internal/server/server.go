package server

import (
	"context"
	"directfin/internal/api/dlna"
	"directfin/internal/api/emby"
	"directfin/internal/api/invidious"
	"directfin/internal/api/jellyfin"
	"directfin/internal/api/plex"
	"directfin/internal/api/subsonic"
	webapi "directfin/internal/api/web"
	"directfin/internal/auth"
	"directfin/internal/config"
	"directfin/internal/identity"
	"directfin/internal/library"
	"directfin/internal/metrics"
	"directfin/internal/musiccatalog"
	"directfin/internal/scanner"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"time"
)

func Main() {
	if len(os.Args) > 1 && os.Args[1] == "user" {
		if err := userCommand(os.Args[2:], os.Stdin); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		healthcheck()
		return
	}
	level := slog.LevelInfo
	if config.Env("DIRECTFIN_DEBUG", "false") == "true" {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level})))
	if err := Run(); err != nil {
		slog.Error("server stopped", "error", err.Error())
		os.Exit(1)
	}
}

// newMonitor wires the enabled protocol adapters to the shared library.
type dlnaContextKey struct{}

func newMonitor(c config.Config, store *library.Store) *metrics.Monitor {
	return newMonitorWithAdapters(c, store, nil)
}

func newMonitorWithAdapters(c config.Config, store *library.Store, multi *multiuserAdapters, catalog ...*musiccatalog.Provider) *metrics.Monitor {
	monitor := &metrics.Monitor{Store: store, Handler: http.NotFoundHandler(), MetricsToken: c.MetricsToken, MusicRequired: c.Subsonic, VideoRequired: c.Jellyfin || c.Emby || c.Plex || c.DLNA || c.Web}
	creds := auth.Credentials{}
	if !c.Multiuser {
		creds = auth.New(c.Username, c.Password, c.TokenSecret, library.ID(c.ServerID))
	}
	limiter := &auth.Limiter{}
	var jf, em, px, browser, music http.Handler
	var remote *subsonic.RemoteMusic
	if !c.Multiuser && c.Subsonic {
		remote = subsonic.NewRemoteMusic(c.InvidiousOrigin, c.RemoteMusicMode, c.YTMusicOrigin)
		if len(catalog) > 0 {
			remote = remote.WithCatalogProvider(catalog[0])
		}
		music = &subsonic.Adapter{Store: store, Credentials: creds, Limiter: limiter, Origin: c.WebOrigin, Remote: remote, ScanStatus: func() (bool, int64) { return monitor.MusicScanning.Load(), monitor.MusicLastScan.Load() }}
	}
	if !c.Multiuser && c.Web {
		browser = &webapi.Adapter{Store: store, Credentials: creds, Limiter: limiter, Cast: c.Cast, CastBase: c.CastBase, Music: c.Subsonic, Remote: remote}
	}

	if !c.Multiuser && c.Jellyfin {
		jf = &jellyfin.Adapter{Store: store, Credentials: creds, Origin: c.WebOrigin, Debug: c.Debug, SharedLimiter: limiter, PublicArtwork: c.PublicArtwork, SignedSourceIDs: c.JellyfinSignedSourceIDs}
	}
	if !c.Multiuser && c.Emby {
		adapter := emby.New(store, creds, c.WebOrigin, c.Debug, limiter)
		adapter.PublicUser = c.EmbyPublicUser
		adapter.PublicArtwork = c.PublicArtwork
		em = adapter
	}
	if c.Multiuser && multi != nil {
		jf, em, browser, music = multi.jellyfin, multi.emby, multi.browser, multi.music
		if scanner, ok := music.(interface{ SetScanStatus(func() (bool, int64)) }); ok {
			scanner.SetScanStatus(func() (bool, int64) { return monitor.MusicScanning.Load(), monitor.MusicLastScan.Load() })
		}
	}
	if !c.Multiuser && c.Plex {
		px = &plex.Adapter{Store: store, Token: c.PlexToken, ServerID: library.ID(c.ServerID + ":plex"), Origin: c.WebOrigin}
	}
	monitor.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d, ok := r.Context().Value(dlnaContextKey{}).(*dlna.Adapter); ok && !c.Multiuser {
			d.ServeHTTP(w, r)
			return
		}
		if browser != nil && browserRootRequest(r) {
			w.Header().Add("Vary", "Accept")
			http.Redirect(w, r, "/browse/", http.StatusSeeOther)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/")
		first, rest, _ := strings.Cut(path, "/")
		var h http.Handler
		switch strings.ToLower(first) {
		case "rest":
			if music == nil {
				http.NotFound(w, r)
				return
			}
			music.ServeHTTP(w, r)
			return
		case "browse":
			if browser == nil {
				http.NotFound(w, r)
				return
			}
			browser.ServeHTTP(w, r)
			return
		case "dlna":
			http.NotFound(w, r)
			return
		case "jellyfin":
			h = jf
		case "emby":
			h = em
		case "plex":
			h = px
		default:
			if first == "library" || first == "identity" || first == "search" {
				h = px
			} else if path == "" && px != nil && jf == nil && em == nil {
				h = px
			} else if jf != nil {
				h = jf
			} else {
				h = em
			}
			if h == nil {
				http.NotFound(w, r)
				return
			}
			h.ServeHTTP(w, r)
			return
		}
		if h == nil {
			http.NotFound(w, r)
			return
		}
		clone := r.Clone(r.Context())
		clone.URL.Path = "/" + rest
		clone.URL.RawPath = ""
		h.ServeHTTP(w, clone)
	})
	monitor.Classify = func(p string) string {
		path := strings.TrimPrefix(p, "/")
		first, _, _ := strings.Cut(path, "/")
		switch strings.ToLower(first) {
		case "rest":
			cmd := strings.TrimSuffix(strings.TrimPrefix(path, "rest/"), ".view")
			switch cmd {
			case "stream", "download":
				return "audio"
			case "getCoverArt":
				return "image"
			default:
				return "library"
			}
		case "browse", "dlna":
			if strings.HasPrefix(p, "/browse/cast-receiver/") {
				return castRouteFamily(p)
			}
			if strings.HasPrefix(path, "browse/audio/") {
				return "audio"
			}
			if strings.HasPrefix(path, "browse/music-art/") || strings.HasPrefix(path, "browse/cast-art/") {
				return "image"
			}
			if strings.HasPrefix(path, "browse/media/") || strings.HasPrefix(path, "dlna/media/") {
				return "video"
			}
			if strings.HasPrefix(path, "browse/art/") || strings.HasPrefix(path, "dlna/art/") {
				return "image"
			}
			return "other"
		case "plex", "library", "identity", "search":
			return plex.RouteFamily(p)
		default:
			return jellyfin.RouteFamily(p)
		}
	}

	return monitor
}

// Dedicated listeners expose the same adapters and monitor without path prefixes.
func protocolListener(m *metrics.Monitor, protocol string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/healthz", "/readyz", "/readyz/video", "/readyz/music", "/metrics":
			m.ServeHTTP(w, r)
			return
		}
		first, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if strings.EqualFold(first, protocol) {
			m.ServeHTTP(w, r)
			return
		}
		clone := r.Clone(r.Context())
		clone.URL.Path = "/" + protocol + "/" + strings.TrimPrefix(r.URL.Path, "/")
		clone.URL.RawPath = ""
		m.ServeHTTP(w, clone)
	})
}

func Run() error {
	c, e := config.Load()
	if e != nil {
		return e
	}
	invConfig, invEnabled, err := invidious.Load(os.Getenv)
	if err != nil {
		return err
	}
	youtubeWeb, err := config.APIEnabled("DIRECTFIN_API_YOUTUBE_WEB", false)
	if err != nil {
		return err
	}
	if youtubeWeb && (!c.Multiuser || !c.Web || !invEnabled || invConfig.AuthMode != "multiuser") {
		return errors.New("YouTube Web requires multiuser Web and the multiuser Invidious adapter")
	}
	var catalog *musiccatalog.Provider
	if invEnabled && invConfig.CatalogURL != "" && c.Subsonic && c.InvidiousOrigin != "" && c.YTMusicOrigin != "" {
		catalog = musiccatalog.NewProvider()
		invConfig.CatalogProvider = catalog
	}
	var inv http.Handler
	if invEnabled && invConfig.AuthMode == "multiuser" && (!c.Multiuser || !c.Web || invConfig.PublicURL == "") {
		return errors.New("Invidious multiuser mode requires Directfin multiuser, Web and a public Invidious origin")
	}
	store := &library.Store{}
	var multi *multiuserAdapters
	if c.Multiuser {
		db, err := openIdentity(c)
		if err != nil {
			return err
		}
		defer db.Close()
		service := identity.NewService(db)
		invWeb := invidiousWebConfig{catalog: catalog}
		if invEnabled && invConfig.AuthMode == "multiuser" {
			credentials, err := identity.NewInvidiousCredentials(service)
			if err != nil {
				return errors.New("could not initialize Invidious credentials")
			}
			adapter, err := invidious.NewMultiuser(invConfig, invidiousAuthorizer{credentials: credentials})
			if err != nil {
				return err
			}
			if invConfig.LocalMusicEnabled {
				if !c.Subsonic {
					return errors.New("local Invidious music requires DIRECTFIN_API_SUBSONIC for music indexing")
				}
				if err := adapter.EnableLocalMusic(store); err != nil {
					return err
				}
			}
			if invConfig.HistoryEnabled {
				allowHTTP := os.Getenv("DIRECTFIN_INVIDIOUS_HISTORY_ALLOW_INSECURE_HTTP") == "true"
				if err := adapter.EnableHistory(invidiousAuthorizer{credentials: credentials}, allowHTTP); err != nil {
					return err
				}
			}
			inv = adapter
			invWeb = invidiousWebConfig{credentials: credentials, origin: invConfig.PublicURL, catalog: catalog}
			if youtubeWeb {
				invWeb.youtube = adapter
			}
		}
		multi, err = buildMultiuserAdapters(c, store, service, invWeb)
		if err != nil {
			return err
		}
		slog.Info("multiuser authentication enabled", "driver", c.DatabaseDriver)
	}
	if invEnabled && inv == nil {
		inv, err = invidious.New(invConfig)
		if err != nil {
			return err
		}
	}
	monitor := newMonitorWithAdapters(c, store, multi, catalog)
	if adapter, ok := inv.(*invidious.Adapter); ok {
		monitor.ExtraMetrics = adapter.WriteMetrics
	}
	slog.Info("API configuration", "jellyfin", c.Jellyfin, "emby", c.Emby, "plex", c.Plex, "dlna", c.DLNA, "web", c.Web, "cast", c.Cast, "subsonic", c.Subsonic)
	if c.Cast {
		slog.Info("Cast media origin", "origin", c.CastBase)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	refresh := newRefresher(ctx, c, store, monitor)

	type endpoint struct {
		protocol, address string
		handler           http.Handler
	}
	endpoints := []endpoint{{"shared", c.Listen, monitor}}
	if inv != nil {
		endpoints = append(endpoints, endpoint{"invidious", invConfig.Listen, inv})
	}
	if c.Emby && c.EmbyListen != "off" {
		endpoints = append(endpoints, endpoint{"emby", c.EmbyListen, protocolListener(monitor, "emby")})
	}
	if c.Plex && c.PlexListen != "off" {
		endpoints = append(endpoints, endpoint{"plex", c.PlexListen, protocolListener(monitor, "plex")})
	}
	var discovery *dlna.Adapter
	if c.DLNA {
		id := library.ID(c.ServerID + ":dlna")
		uuid := id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:]
		discovery = &dlna.Adapter{Store: store, Base: c.DLNABase, UUID: uuid, Networks: c.DLNANetworks, UpdateID: func() uint64 { return uint64(monitor.ScanSuccess.Load()) }}
		endpoints = append(endpoints, endpoint{"dlna", c.DLNAListen, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/dlna/") {
				http.NotFound(w, r)
				return
			}
			monitor.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), dlnaContextKey{}, discovery)))
		})})
	}
	var servers []*http.Server
	var listeners []net.Listener
	for _, ep := range endpoints {
		ln, err := net.Listen("tcp", ep.address)
		if err != nil {
			for _, l := range listeners {
				l.Close()
			}
			return fmt.Errorf("%s listener: %w", ep.protocol, err)
		}
		listeners = append(listeners, ln)
		servers = append(servers, &http.Server{Addr: ep.address, Handler: ep.handler, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 64 << 10})
		slog.Info("server listening", "protocol", ep.protocol, "address", ln.Addr().String())
	}
	var udp *net.UDPConn
	if discovery != nil {
		udp, e = discovery.Listen(c.DLNAInterface)
		if e != nil {
			for _, l := range listeners {
				l.Close()
			}
			return fmt.Errorf("DLNA SSDP: %w", e)
		}
		defer udp.Close()
		slog.Info("SSDP discovery listening", "address", "239.255.255.250:1900")
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if e := refresh(); e != nil && ctx.Err() == nil {
			slog.Error("initial scan failed", "error", e.Error())
		}
		t := time.NewTicker(c.ScanInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if e := refresh(); e != nil && ctx.Err() == nil {
					slog.Error("scan failed", "error", e.Error())
				}
			}
		}
	}()
	errc := make(chan error, len(servers)+1)
	var discoveryDone chan struct{}
	if udp != nil {
		discoveryDone = make(chan struct{})
		go func() {
			defer close(discoveryDone)
			if e := discovery.Discover(ctx, udp); e != nil {
				errc <- fmt.Errorf("DLNA SSDP: %w", e)
			}
		}()
	}
	for i, srv := range servers {
		ln := listeners[i]
		go func() { errc <- srv.Serve(ln) }()
	}
	var serveErr error
	select {
	case serveErr = <-errc:
		stop()
	case <-ctx.Done():
	}
	monitor.Draining.Store(true)
	if udp != nil {
		udp.Close()
		<-discoveryDone
	}
	slog.Info("shutdown started")
	shutdown, cancel := context.WithTimeout(context.Background(), c.ShutdownTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, srv := range servers {
		wg.Add(1)
		go func(s *http.Server) {
			defer wg.Done()
			if err := s.Shutdown(shutdown); err != nil {
				s.Close()
				slog.Warn("shutdown deadline reached")
			}
		}(srv)
	}
	wg.Wait()
	select {
	case <-done:
	case <-shutdown.Done():
	}
	slog.Info("shutdown complete")
	return serveErr
}
func healthcheck() {
	addr := config.Env("DIRECTFIN_LISTEN", ":8096")
	host, port, e := net.SplitHostPort(addr)
	if e != nil {
		os.Exit(1)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
		if strings.HasPrefix(addr, "[::]") {
			host = "::1"
		}
	}
	c := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{}}
	r, e := c.Get("http://" + net.JoinHostPort(host, port) + "/readyz")
	if e != nil {
		os.Exit(1)
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		os.Exit(1)
	}
}

// One scheduler owns all snapshot publication. Each library can become ready or
// recover independently, and failed refreshes never erase its previous data.
func newRefresher(ctx context.Context, c config.Config, store *library.Store, monitor *metrics.Monitor) func() error {
	var cacheAttempted, cacheDirty bool
	return func() error {
		start := time.Now()
		monitor.Scanning.Store(true)
		defer monitor.Scanning.Store(false)
		defer func() { monitor.ScanNanos.Store(time.Since(start).Nanoseconds()) }()
		old := store.Load()
		x := &library.Index{}
		if old != nil {
			*x = *old
		}
		changed := false
		var errs []error
		if monitor.VideoRequired {
			begin := time.Now()
			v, e := scanner.ScanContext(ctx, c.Movies, c.TV)
			monitor.VideoScanNanos.Store(time.Since(begin).Nanoseconds())
			if e != nil {
				errs = append(errs, fmt.Errorf("video scan: %w", e))
			} else if ctx.Err() == nil && (!reflect.DeepEqual(x.Items, v.Items) || !reflect.DeepEqual(x.Views, v.Views)) {
				first := x.Items == nil
				v.Music = x.Music
				store.Store(v)
				x = &library.Index{}
				*x = *v
				changed = true
				if first {
					slog.Info("video library ready", "items", len(v.Items), "duration_ms", time.Since(begin).Milliseconds())
				}
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if c.Subsonic {
			begin := time.Now()
			monitor.MusicScanning.Store(true)
			prev := x.Music
			if !cacheAttempted && c.CacheDir != "" {
				cacheAttempted = true
				cached, e := scanner.LoadMusicCache(c.CacheDir, c.Music)
				if e == nil {
					prev = cached
					monitor.CacheLoads.Add(1)
					slog.Info("music metadata cache loaded", "tracks", len(cached.Tracks))
				} else if !os.IsNotExist(e) {
					monitor.CacheErrors.Add(1)
					slog.Warn("music metadata cache ignored", "error", e.Error())
				}
				cacheDirty = true
			}
			var stats scanner.MusicScanStats
			m, e := scanner.ScanMusicWithOptions(ctx, c.Music, prev, c.MusicWorkers, &stats)
			monitor.MusicScanning.Store(false)
			monitor.MusicScanNanos.Store(time.Since(begin).Nanoseconds())
			monitor.MusicHits.Store(stats.Hits)
			monitor.MusicMisses.Store(stats.Misses)
			monitor.MusicWalkNanos.Store(stats.Walk.Nanoseconds())
			monitor.MusicReadNanos.Store(stats.Metadata.Nanoseconds())
			monitor.MusicIndexNanos.Store(stats.Index.Nanoseconds())
			if e != nil {
				errs = append(errs, fmt.Errorf("music scan: %w", e))
			} else if ctx.Err() == nil {
				first := x.Music == nil
				if !reflect.DeepEqual(x.Music, m) {
					x.Music = m
					store.Store(x)
					changed = true
					cacheDirty = true
				}
				monitor.MusicLastScan.Store(time.Now().Unix())
				if first {
					slog.Info("music library ready", "tracks", len(m.Tracks), "duration_ms", time.Since(begin).Milliseconds())
				}
				slog.Info("music scan completed", "cache_hits", stats.Hits, "cache_misses", stats.Misses, "walk_and_read_ms", stats.Walk.Milliseconds(), "metadata_worker_ms", stats.Metadata.Milliseconds(), "index_ms", stats.Index.Milliseconds())
				if c.CacheDir != "" && cacheDirty {
					if e := scanner.SaveMusicCache(ctx, c.CacheDir, c.Music, m); e != nil {
						monitor.CacheErrors.Add(1)
						slog.Warn("music metadata cache write failed", "error", e.Error())
					} else {
						cacheDirty = false
						monitor.CacheWrites.Add(1)
					}
				}
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(errs) > 0 {
			monitor.ScanErrors.Add(1)
			return errors.Join(errs...)
		}
		if store.Load() == nil {
			store.Store(x)
		}
		monitor.ScanSuccess.Add(1)
		monitor.LastScan.Store(time.Now().Unix())
		tracks := 0
		if x.Music != nil {
			tracks = len(x.Music.Tracks)
		}
		slog.Info("library scanned", "music_tracks", tracks, "items", len(x.Items), "duration_ms", time.Since(start).Milliseconds(), "unchanged", !changed)
		return nil
	}
}
