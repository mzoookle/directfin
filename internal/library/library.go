package library

import (
	"crypto/sha256"
	"encoding/hex"
	"sync/atomic"
)

type Item struct {
	ID, Name, Type, Parent, Series, Season, Path, Primary, Backdrop string
	Year, Number, SeasonNumber                                      int
	Modified                                                        int64 // newest media file modification time, not import date
	Providers                                                       map[string]string
	Files                                                           []string
	Sizes                                                           map[string]int64
}
type Index struct {
	Items map[string]*Item
	Views []*Item
	Music *Music
}

func ID(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:16]) }

type Store struct{ atomic.Pointer[Index] }
