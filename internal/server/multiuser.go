package server

import (
	"context"
	"directfin/internal/api/emby"
	"directfin/internal/api/mediabrowser"
	"directfin/internal/api/subsonic"
	webapi "directfin/internal/api/web"
	"directfin/internal/api/webauth"
	"directfin/internal/auth"
	"directfin/internal/config"
	"directfin/internal/identity"
	"directfin/internal/library"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"time"
)

type multiuserAdapters struct{ jellyfin, emby, browser, music http.Handler }

func openIdentity(c config.Config) (identity.Store, error) {
	if !c.Multiuser {
		return nil, errors.New("multiuser mode is disabled")
	}
	if err := c.ValidateMultiuser(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var db identity.Store
	var err error
	switch c.DatabaseDriver {
	case "bbolt":
		db, err = identity.OpenBolt(ctx, filepath.Join(c.DataDir, "identity.db"))
	case "postgres":
		db, err = identity.OpenPostgres(ctx, c.DatabaseURL)
	default:
		return nil, errors.New("unsupported identity database driver")
	}
	if err != nil {
		return nil, fmt.Errorf("could not open %s identity database; check configuration, access, lock and schema", c.DatabaseDriver)
	}
	return db, nil
}

func buildMultiuserAdapters(c config.Config, lib *library.Store, service *identity.Service, invWeb ...invidiousWebConfig) (*multiuserAdapters, error) {
	if !c.Multiuser || service == nil || lib == nil {
		return nil, errors.New("multiuser adapters require an identity service and library")
	}
	if err := c.ValidateMultiuser(); err != nil {
		return nil, err
	}
	a := &multiuserAdapters{}
	var musicCredentials *identity.SubsonicCredentials
	var remote *subsonic.RemoteMusic
	if c.Subsonic {
		var err error
		musicCredentials, err = identity.NewSubsonicCredentials(service, c.SubsonicEncryptionKey)
		if err != nil {
			return nil, errors.New("could not initialize multiuser music credentials")
		}
		remote = subsonic.NewRemoteMusic(c.InvidiousOrigin, c.RemoteMusicMode, c.YTMusicOrigin)
		if len(invWeb) > 0 {
			remote = remote.WithCatalogProvider(invWeb[0].catalog)
		}
		if c.InvidiousOrigin != "" && remote == nil {
			return nil, errors.New("could not initialize remote music provider")
		}
		a.music, err = subsonic.NewMultiuserMusic(musicCredentials, lib, c.WebOrigin, remote)
		if err != nil {
			return nil, err
		}
	}
	creds := auth.Credentials{ServerID: library.ID(c.ServerID)}
	if c.Jellyfin {
		h, err := mediabrowser.NewMultiuserAdapterWithGrants(&mediabrowser.Adapter{Store: lib, Credentials: creds, Origin: c.WebOrigin, Debug: c.Debug, SignedSourceIDs: c.JellyfinSignedSourceIDs}, service, c.TokenSecret)
		if err != nil {
			return nil, errors.New("could not initialize Jellyfin multiuser adapter")
		}
		a.jellyfin = h
	}
	if c.Emby {
		h, err := mediabrowser.NewMultiuserAdapterWithGrants(emby.New(lib, creds, c.WebOrigin, c.Debug, nil), service, c.TokenSecret)
		if err != nil {
			return nil, errors.New("could not initialize Emby multiuser adapter")
		}
		a.emby = h
	}
	if c.Web {
		var h *webauth.Handler
		var err error
		if c.WebAuth.OIDCEnabled {
			policy := identity.OIDCPolicy{Issuer: c.WebAuth.Issuer, Provisioning: c.WebAuth.Provisioning, AllowedGroup: c.WebAuth.AllowedGroup, AdminGroup: c.WebAuth.AdminGroup, AllowAllUsers: c.WebAuth.AllowAllUsers}
			if _, err := identity.NewOIDCAuthenticator(service, policy); err != nil {
				return nil, errors.New("invalid OIDC account policy")
			}
			flow, err := webauth.NewOIDC(context.Background(), webauth.OIDCConfig{Issuer: c.WebAuth.Issuer, ClientID: c.WebAuth.ClientID, ClientSecret: c.WebAuth.ClientSecret, Origin: c.WebOrigin, AllowInsecureHTTP: c.WebAuth.AllowInsecureHTTP})
			if err != nil {
				return nil, errors.New("OIDC discovery failed; check issuer, TLS and connectivity")
			}
			h, err = webauth.NewWithOIDC(service, c.WebOrigin, flow, policy, c.WebAuth.LocalLogin, c.WebAuth.AllowInsecureHTTP)
			if err != nil {
				return nil, errors.New("could not initialize OIDC web authentication")
			}
		} else {
			h, err = webauth.New(service, c.WebOrigin, c.WebAuth.AllowInsecureHTTP)
			if err != nil {
				return nil, errors.New("could not initialize local web authentication")
			}
		}
		if c.WebAuth.SetupToken != "" {
			if err := h.EnableSetup(service, c.WebAuth.SetupToken); err != nil {
				return nil, err
			}
		}
		if err := h.EnableProfile(c.Jellyfin, c.Emby); err != nil {
			return nil, err
		}
		if len(invWeb) > 0 && invWeb[0].credentials != nil {
			if err := h.EnableInvidious(invWeb[0].credentials, invWeb[0].origin); err != nil {
				return nil, err
			}
		}
		if err := h.EnableAdmin(); err != nil {
			return nil, err
		}
		if musicCredentials != nil {
			if err := h.EnableMusicCredentials(musicCredentials); err != nil {
				return nil, err
			}
		}
		if c.Cast {
			grants, e := identity.NewCastGrants(service, c.TokenSecret)
			if e != nil {
				return nil, e
			}
			a.browser, err = webapi.NewMultiuserBrowserWithCast(lib, h, c.Subsonic, remote, grants, c.CastBase)
		} else {
			a.browser, err = webapi.NewMultiuserBrowserWithMusic(lib, h, c.Subsonic, remote)
		}
		if err != nil {
			return nil, err
		}
		if len(invWeb) > 0 && invWeb[0].youtube != nil {
			if err := webapi.EnableYoutube(a.browser, invWeb[0].youtube); err != nil {
				return nil, err
			}
		}
	}
	return a, nil
}

// Operator-only CLI. Passwords are read from stdin, not arguments or environment.
// bbolt requires the server to be stopped; the same command works with PostgreSQL.
func userCommand(args []string, in io.Reader) error {
	if !validUserCommand(args) {
		return errors.New("usage: directfin user create USER member|admin; directfin user passwd|disable|enable USER (password on stdin); directfin user link-oidc USER ISSUER SUBJECT")
	}
	c, err := config.Load()
	if err != nil {
		return errors.New("invalid Directfin configuration; check multiuser settings")
	}
	db, err := openIdentity(c)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err = applyUserCommand(ctx, db, args, in); err != nil {
		return err
	}
	fmt.Println("User operation completed")
	return nil
}

func validUserCommand(args []string) bool {
	if len(args) == 4 {
		return args[0] == "link-oidc"
	}
	if len(args) == 3 {
		return args[0] == "create" && (args[2] == "member" || args[2] == "admin")
	}
	return len(args) == 2 && (args[0] == "passwd" || args[0] == "disable" || args[0] == "enable")
}

func applyUserCommand(ctx context.Context, db identity.Store, args []string, in io.Reader) error {
	if !validUserCommand(args) {
		return errors.New("invalid user command")
	}
	var hash string
	if args[0] == "create" || args[0] == "passwd" {
		password, err := readUserPassword(in)
		if err != nil {
			return err
		}
		hash, err = identity.HashPassword(password)
		if err != nil {
			return errors.New("password must be 12–1024 bytes")
		}
	}
	if args[0] == "create" {
		u, err := identity.NewUser(args[1], identity.NormalizeUsername(args[1]), identity.Role(args[2]))
		if err != nil {
			return errors.New("invalid username or role")
		}
		u.PasswordHash = hash
		if err = db.Create(ctx, u); err != nil {
			if errors.Is(err, identity.ErrConflict) {
				return errors.New("username already exists")
			}
			return errors.New("account creation failed")
		}
		return nil
	}
	u, err := db.ByUsername(ctx, args[1])
	if err != nil {
		return errors.New("account lookup failed")
	}
	if args[0] == "link-oidc" {
		store, ok := db.(identity.OIDCStore)
		if !ok {
			return errors.New("OIDC identity storage unavailable")
		}
		if err := store.LinkOIDCUser(ctx, identity.OIDCKey{Issuer: args[2], Subject: args[3]}, u.ID); err != nil {
			if errors.Is(err, identity.ErrConflict) {
				return errors.New("OIDC identity or account is already linked")
			}
			if errors.Is(err, identity.ErrInvalid) {
				return errors.New("invalid OIDC issuer or subject")
			}
			return errors.New("OIDC link failed")
		}
		return nil
	}
	switch args[0] {
	case "passwd":
		u.PasswordHash = hash
	case "disable":
		u.Disabled = true
	case "enable":
		u.Disabled = false
	}
	if _, err = db.Update(ctx, u); err != nil {
		return errors.New("account update failed; retry if the account changed concurrently")
	}
	return nil
}
