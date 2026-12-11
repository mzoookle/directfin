package config

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Multiuser startup is intentionally restricted to the fully migrated APIs.
func (c *Config) loadMultiuser() error {
	var err error
	c.Multiuser, err = APIEnabled("DIRECTFIN_MULTIUSER_ENABLED", false)
	if err != nil || !c.Multiuser {
		return err
	}
	if err = c.loadWebAuth(); err != nil {
		return err
	}
	if c.Subsonic {
		c.SubsonicEncryptionKey = os.Getenv("DIRECTFIN_SUBSONIC_ENCRYPTION_KEY")
	}
	if err = c.ValidateMultiuser(); err != nil {
		return err
	}
	c.DatabaseDriver = Env("DIRECTFIN_DATABASE_DRIVER", "bbolt")
	switch c.DatabaseDriver {
	case "bbolt":
		c.DataDir = os.Getenv("DIRECTFIN_DATA_DIR")
		if !filepath.IsAbs(c.DataDir) || filepath.Clean(c.DataDir) == "/" {
			return errors.New("DIRECTFIN_DATA_DIR must be an absolute private dedicated directory")
		}
		real, e := filepath.EvalSymlinks(c.DataDir)
		if e != nil {
			return errors.New("DIRECTFIN_DATA_DIR must already exist")
		}
		c.DataDir = real
		if c.DataDir == "/" {
			return errors.New("DIRECTFIN_DATA_DIR cannot be root")
		}
		for _, root := range []string{c.Movies, c.TV, c.Music, c.CacheDir} {
			if root == "" {
				continue
			}
			p, e := filepath.Abs(root)
			if e != nil {
				return errors.New("invalid media or cache directory")
			}
			// Resolve existing ancestors even for paths which do not yet exist.
			p, e = resolveExisting(p)
			if e != nil {
				return errors.New("invalid media or cache directory")
			}
			if within(p, c.DataDir) || within(c.DataDir, p) {
				return errors.New("identity directory must be separate from media and cache directories")
			}
		}
	case "postgres":
		c.DatabaseURL = os.Getenv("DIRECTFIN_DATABASE_URL")
		if strings.TrimSpace(c.DatabaseURL) == "" {
			return errors.New("DIRECTFIN_DATABASE_URL is required for postgres")
		}
	default:
		return errors.New("DIRECTFIN_DATABASE_DRIVER must be bbolt or postgres")
	}
	return nil
}

// ValidateMultiuser also protects adapter construction with manually built config values.
func (c Config) ValidateMultiuser() error {
	if !c.Multiuser {
		return nil
	}
	if !c.Jellyfin && !c.Emby && !c.Web {
		return errors.New("multiuser mode requires Jellyfin, Emby or Web")
	}
	if c.Plex || c.DLNA || c.PublicArtwork || c.EmbyPublicUser {
		return errors.New("multiuser mode does not support Plex, DLNA, public artwork or public users yet")
	}
	if c.Cast {
		if base, err := baseURL(c.CastBase); !c.Web || err != nil || base != c.CastBase {
			return errors.New("multiuser Cast requires Web and a valid DIRECTFIN_CAST_MEDIA_BASE_URL")
		}
	}
	if c.InvidiousOrigin != "" || c.YTMusicOrigin != "" {
		if !c.Subsonic || c.InvidiousOrigin == "" {
			return errors.New("remote music requires Subsonic and an Invidious origin")
		}
		if c.RemoteMusicMode != "combined" && c.RemoteMusicMode != "fallback" {
			return errors.New("invalid remote music search mode")
		}
		for _, origin := range []string{c.InvidiousOrigin, c.YTMusicOrigin} {
			if origin == "" {
				continue
			}
			if canonical, err := baseURL(origin); err != nil || canonical != origin {
				return errors.New("invalid remote music provider origin")
			}
		}
	}
	if c.Subsonic {
		if !c.Web {
			return errors.New("multiuser Subsonic requires DIRECTFIN_API_WEB=true for credential management")
		}
		key, err := hex.DecodeString(c.SubsonicEncryptionKey)
		var nonzero byte
		for _, b := range key {
			nonzero |= b
		}
		clear(key)
		if err != nil || len(c.SubsonicEncryptionKey) != 64 || nonzero == 0 || strings.EqualFold(c.SubsonicEncryptionKey, c.TokenSecret) {
			return errors.New("DIRECTFIN_SUBSONIC_ENCRYPTION_KEY must be an independent nonzero 32-byte hex key")
		}
	}
	if err := c.validateWebAuth(); err != nil {
		return err
	}
	if len(c.TokenSecret) < 32 || placeholder(c.TokenSecret) {
		return errors.New("DIRECTFIN_TOKEN_SECRET must be a private signing secret of at least 32 characters")
	}
	return nil
}

func within(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func resolveExisting(p string) (string, error) {
	real, err := filepath.EvalSymlinks(p)
	if err == nil {
		return real, nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	// A dangling symlink is not safe to treat as a nonexistent directory.
	if _, e := os.Lstat(p); e == nil || !os.IsNotExist(e) {
		return "", err
	}
	parent := filepath.Dir(p)
	if parent == p {
		return "", err
	}
	real, err = resolveExisting(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(real, filepath.Base(p)), nil
}
