package identity

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	bolt "go.etcd.io/bbolt"
)

var usersBucket = []byte("users_v1")
var namesBucket = []byte("usernames_v1")
var sessionsBucket = []byte("sessions_v2")
var oidcLinksBucket = []byte("oidc_links_v4")
var oidcUsersBucket = []byte("oidc_users_v4")
var metadataBucket = []byte("identity_metadata")

type boltStore struct{ db *bolt.DB }
type storedUser struct {
	User
	Hash string `json:"passwordHash,omitempty"`
}

// OpenBolt expects a private dedicated local directory, never a media mount.
// bbolt's exclusive file lock intentionally limits use to one process.
func OpenBolt(ctx context.Context, filename string) (Store, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(filename) {
		return nil, ErrInvalid
	}
	dir, err := os.Stat(filepath.Dir(filename))
	if err != nil {
		return nil, err
	}
	if !dir.IsDir() || dir.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("identity directory must be private (0700)")
	}
	if fi, e := os.Lstat(filename); e == nil {
		if !fi.Mode().IsRegular() || fi.Mode().Perm()&0077 != 0 {
			return nil, fmt.Errorf("identity database must be a private regular file")
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	db, err := bolt.Open(filename, 0600, &bolt.Options{Timeout: 2 * time.Second})
	if err != nil {
		return nil, err
	}
	err = db.Update(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		m, err := tx.CreateBucketIfNotExists(metadataBucket)
		if err != nil {
			return err
		}
		version := m.Get([]byte("version"))
		if version != nil && string(version) != "1" && string(version) != "2" && string(version) != "3" && string(version) != "4" && string(version) != "5" && string(version) != "6" && string(version) != "7" && string(version) != "8" && string(version) != "9" && string(version) != "10" && string(version) != "11" && string(version) != "12" && string(version) != "13" && string(version) != "14" {
			return fmt.Errorf("unsupported identity schema")
		}
		if (string(version) == "7" || string(version) == "8" || string(version) == "9" || string(version) == "10" || string(version) == "11" || string(version) == "12" || string(version) == "13" || string(version) == "14") && tx.Bucket(libraryPermissionsBucket) == nil {
			return fmt.Errorf("missing library permission bucket")
		}
		if (string(version) == "8" || string(version) == "9" || string(version) == "10" || string(version) == "11" || string(version) == "12" || string(version) == "13" || string(version) == "14") && tx.Bucket(invidiousBucket) == nil {
			return fmt.Errorf("missing Invidious credential bucket")
		}
		if (string(version) == "9" || string(version) == "10" || string(version) == "11" || string(version) == "12" || string(version) == "13" || string(version) == "14") && tx.Bucket(invidiousHistoryBucket) == nil {
			return fmt.Errorf("missing Invidious history bucket")
		}
		if (string(version) == "10" || string(version) == "11" || string(version) == "12" || string(version) == "13" || string(version) == "14") && tx.Bucket(invidiousSubscriptionsBucket) == nil {
			return fmt.Errorf("missing Invidious subscriptions bucket")
		}
		if (string(version) == "11" || string(version) == "12" || string(version) == "13" || string(version) == "14") && tx.Bucket(invidiousPlaylistsBucket) == nil {
			return fmt.Errorf("missing Invidious playlists bucket")
		}
		if (string(version) == "12" || string(version) == "13" || string(version) == "14") && tx.Bucket(invidiousProgressBucket) == nil {
			return fmt.Errorf("missing Invidious progress bucket")
		}
		if _, err = tx.CreateBucketIfNotExists(invidiousProgressBucket); err != nil {
			return err
		}
		if (string(version) == "13" || string(version) == "14") && tx.Bucket(invidiousWatchLaterBucket) == nil {
			return fmt.Errorf("missing Invidious Watch Later bucket")
		}
		if _, err = tx.CreateBucketIfNotExists(invidiousWatchLaterBucket); err != nil {
			return err
		}
		if err := m.Put([]byte("version"), []byte("14")); err != nil {
			return err
		}
		if _, err = tx.CreateBucketIfNotExists(usersBucket); err != nil {
			return err
		}
		if _, err = tx.CreateBucketIfNotExists(namesBucket); err != nil {
			return err
		}
		if _, err = tx.CreateBucketIfNotExists(sessionsBucket); err != nil {
			return err
		}
		if _, err = tx.CreateBucketIfNotExists(oidcLinksBucket); err != nil {
			return err
		}
		if _, err = tx.CreateBucketIfNotExists(oidcUsersBucket); err != nil {
			return err
		}
		if _, err = tx.CreateBucketIfNotExists(subsonicBucket); err != nil {
			return err
		}
		if _, err = tx.CreateBucketIfNotExists(subsonicKeysBucket); err != nil {
			return err
		}
		if _, err = tx.CreateBucketIfNotExists(libraryPermissionsBucket); err != nil {
			return err
		}
		if _, err = tx.CreateBucketIfNotExists(invidiousBucket); err != nil {
			return err
		}
		if _, err = tx.CreateBucketIfNotExists(invidiousHistoryBucket); err != nil {
			return err
		}
		if _, err = tx.CreateBucketIfNotExists(invidiousSubscriptionsBucket); err != nil {
			return err
		}
		_, err = tx.CreateBucketIfNotExists(invidiousPlaylistsBucket)
		return err
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	return &boltStore{db}, nil
}
func (s *boltStore) Close() error { return s.db.Close() }
func readBoltUser(b *bolt.Bucket, id string) (User, error) {
	raw := b.Get([]byte(id))
	if raw == nil {
		return User{}, ErrNotFound
	}
	var rec storedUser
	if err := json.Unmarshal(raw, &rec); err != nil {
		return User{}, err
	}
	rec.User.PasswordHash = rec.Hash
	if err := validateUser(rec.User); err != nil {
		return User{}, err
	}
	return rec.User, nil
}
func writeBoltUser(b *bolt.Bucket, u User) error {
	raw, err := json.Marshal(storedUser{User: u, Hash: u.PasswordHash})
	if err != nil {
		return err
	}
	return b.Put([]byte(u.ID), raw)
}
func (s *boltStore) Create(ctx context.Context, u User) error {
	if err := validateUser(u); err != nil {
		return err
	}
	if u.Revision != 1 {
		return ErrInvalid
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		b, n := tx.Bucket(usersBucket), tx.Bucket(namesBucket)
		if b.Get([]byte(u.ID)) != nil || n.Get([]byte(u.Username)) != nil {
			return ErrConflict
		}
		if err := writeBoltUser(b, u); err != nil {
			return err
		}
		return n.Put([]byte(u.Username), []byte(u.ID))
	})
}
func (s *boltStore) ByID(ctx context.Context, id string) (u User, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		u, err = readBoltUser(tx.Bucket(usersBucket), id)
		return err
	})
	return
}
func (s *boltStore) ByUsername(ctx context.Context, name string) (u User, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		id := tx.Bucket(namesBucket).Get([]byte(NormalizeUsername(name)))
		if id == nil {
			return ErrNotFound
		}
		u, err = readBoltUser(tx.Bucket(usersBucket), string(id))
		return err
	})
	return
}
func (s *boltStore) Update(ctx context.Context, u User) (User, error) {
	if err := validateUser(u); err != nil {
		return User{}, err
	}
	err := s.db.Update(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		b := tx.Bucket(usersBucket)
		current, err := readBoltUser(b, u.ID)
		if err != nil {
			return err
		}
		if u.Username != current.Username {
			return ErrInvalid
		}
		if u.Revision != current.Revision {
			return ErrConflict
		}
		u.Revision++
		return writeBoltUser(b, u)
	})
	if err != nil {
		return User{}, err
	}
	return u, nil
}
