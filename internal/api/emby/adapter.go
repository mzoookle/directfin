// Package emby exposes the read-only MediaBrowser-compatible API as Emby.
package emby

import (
	"directfin/internal/api/mediabrowser"
	"directfin/internal/auth"
	"directfin/internal/library"
)

func New(store *library.Store, credentials auth.Credentials, origin string, debug bool, limiter *auth.Limiter) *mediabrowser.Adapter {
	return &mediabrowser.Adapter{Store: store, Credentials: credentials, Origin: origin, Debug: debug, SharedLimiter: limiter, ProductName: "Emby Server", Version: "4.9.0.0"}
}
