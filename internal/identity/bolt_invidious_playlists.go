package identity

import (
	"context"
	"directfin/internal/invidiousaccount"
	"encoding/json"
	"errors"
	bolt "go.etcd.io/bbolt"
)

var invidiousPlaylistsBucket = []byte("invidious_playlists_v11")
var invidiousWatchLaterBucket = []byte("invidious_watch_later_v13")

func (s *boltStore) invidiousPlaylists(ctx context.Context, q invidiousPlaylistRequest) (out []invidiousaccount.Playlist, err error) {
	run := func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		u, err := readBoltUser(tx.Bucket(usersBucket), q.id)
		if errors.Is(err, ErrNotFound) {
			return ErrUnauthorized
		}
		if err != nil {
			return err
		}
		if q.web != nil {
			sessions := tx.Bucket(sessionsBucket).Bucket([]byte(q.id))
			if sessions == nil {
				return ErrUnauthorized
			}
			raw := sessions.Get([]byte(q.web.digest))
			if raw == nil {
				return ErrUnauthorized
			}
			var rec Session
			if err = json.Unmarshal(raw, &rec); err != nil {
				return err
			}
			if !q.web.authorized(u, rec) {
				return ErrUnauthorized
			}
		}
		r, err := readBoltInvidious(tx.Bucket(invidiousBucket), q.id)
		if err != nil {
			return err
		}
		mask, err := readLibraryPermissions(tx.Bucket(libraryPermissionsBucket), q.id)
		if err != nil {
			return err
		}
		local, err := q.access(u, r, mask)
		if err != nil {
			return err
		}
		b := tx.Bucket(invidiousPlaylistsBucket)
		if q.change.WatchLater {
			b = tx.Bucket(invidiousWatchLaterBucket)
		}
		if b == nil {
			return ErrInvalid
		}
		ids, err := decodeInvidiousPlaylists(b.Get([]byte(q.id)))
		if err != nil {
			return err
		}
		var stored []invidiousaccount.Playlist
		stored, out, err = q.apply(ids, local)
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if q.readOnly() {
			return nil
		}
		if len(stored) == 0 {
			return b.Delete([]byte(q.id))
		}
		raw, err := json.Marshal(stored)
		if err != nil {
			return err
		}
		if len(raw) > invidiousaccount.PlaylistBytes {
			return ErrConflict
		}
		return b.Put([]byte(q.id), raw)
	}
	if q.readOnly() {
		err = s.db.View(run)
	} else {
		err = s.db.Update(run)
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}
