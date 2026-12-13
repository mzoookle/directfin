package identity

import (
	"context"
	"encoding/json"
	"errors"

	bolt "go.etcd.io/bbolt"
)

func (s *boltStore) listAccounts(ctx context.Context, after string) (page AdminPage, err error) {
	err = s.db.View(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		names, users := tx.Bucket(namesBucket), tx.Bucket(usersBucket)
		c := names.Cursor()
		k, v := c.First()
		if after != "" {
			k, v = c.Seek([]byte(after))
			if string(k) == after {
				k, v = c.Next()
			}
		}
		for ; k != nil; k, v = c.Next() {
			if err := ctx.Err(); err != nil {
				return err
			}
			if len(page.Accounts) == AdminPageSize {
				page.Next = page.Accounts[len(page.Accounts)-1].Username
				break
			}
			u, err := readBoltUser(users, string(v))
			if err != nil {
				return err
			}
			if u.Username != string(k) {
				return ErrInvalid
			}
			a := adminAccount(u)
			a.Permissions, err = readLibraryPermissions(tx.Bucket(libraryPermissionsBucket), u.ID)
			if err != nil {
				return err
			}
			if u.Role == RoleAdmin {
				a.Permissions = LibraryAll
			} else {
				r, err := readBoltInvidious(tx.Bucket(invidiousBucket), u.ID)
				if err != nil {
					return err
				}
				a.RemoteVideo = r.Allowed
			}
			page.Accounts = append(page.Accounts, a)
		}
		return nil
	})
	return
}

func (s *boltStore) mutateMember(ctx context.Context, m adminMutation) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		users := tx.Bucket(usersBucket)
		actor, err := readBoltUser(users, m.actorID)
		if errors.Is(err, ErrNotFound) {
			return ErrUnauthorized
		}
		if err != nil {
			return err
		}
		sessions := tx.Bucket(sessionsBucket).Bucket([]byte(m.actorID))
		if sessions == nil {
			return ErrUnauthorized
		}
		raw := sessions.Get([]byte(m.digest))
		if raw == nil {
			return ErrUnauthorized
		}
		var rec Session
		if err := json.Unmarshal(raw, &rec); err != nil {
			return err
		}
		if !m.authorized(actor, rec) {
			return ErrUnauthorized
		}
		target, err := readBoltUser(users, m.targetID)
		if err != nil {
			return err
		}
		target, err = m.apply(target)
		if err != nil {
			return err
		}
		if m.action == "disable" || m.action == "revoke" || m.action == "reset" {
			for _, name := range [][]byte{subsonicBucket, subsonicKeysBucket} {
				b := tx.Bucket(name)
				if b == nil {
					return ErrInvalid
				}
				if err := b.Delete([]byte(target.ID)); err != nil {
					return err
				}
			}
		}
		if mask, ok := parseLibraryPermissionAction(m.action); ok {
			b := tx.Bucket(libraryPermissionsBucket)
			if b == nil {
				return ErrInvalid
			}
			if err := b.Put([]byte(target.ID), []byte{byte(mask)}); err != nil {
				return err
			}
		}
		if m.action == "remote-video-enable" || m.action == "remote-video-disable" {
			if err := writeBoltInvidious(tx.Bucket(invidiousBucket), target.ID, invidiousRecord{Allowed: m.action == "remote-video-enable"}); err != nil {
				return err
			}
		}
		return writeBoltUser(users, target)
	})
}
