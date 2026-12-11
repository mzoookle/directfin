package identity

import (
	"context"
	"time"
)

// Bound pending authentication reads independently of password hashing and
// streaming. PostgreSQL has a small connection pool; a bounded queue prevents
// request bursts from creating an unlimited number of waiting DB operations.
const maxAuthReads = 32
const authReadTimeout = 5 * time.Second

// beginAuthRead returns a child deadline and a release function. Never pass
// the child context to media dispatch, and never hold admission during a stream.
// The deadline is cooperative: bbolt lock acquisition itself is not cancellable.
func (s *Service) beginAuthRead(parent context.Context) (context.Context, func(), error) {
	if err := parent.Err(); err != nil {
		return nil, nil, err
	}
	select {
	case s.readSlots <- struct{}{}:
	default:
		return nil, nil, ErrBusy
	}
	ctx, cancel := context.WithTimeout(parent, authReadTimeout)
	return ctx, func() { cancel(); <-s.readSlots }, nil
}
