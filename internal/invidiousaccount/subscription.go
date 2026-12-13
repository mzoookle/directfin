// Package invidiousaccount contains bounded account data shared by the API and identity store.
package invidiousaccount

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const SubscriptionLimit = 512
const SubscriptionBytes = 1 << 20

var channelID = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
var localArtistID = regexp.MustCompile(`^UCdf[A-Za-z0-9_-]{19}B$`)

func ValidChannel(id string) bool { return channelID.MatchString(id) }
func LocalArtist(id string) bool  { return localArtistID.MatchString(id) }
func ValidName(name string) bool {
	return name != "" && len(name) <= 256 && strings.TrimSpace(name) == name && utf8.ValidString(name) && strings.IndexFunc(name, unicode.IsControl) < 0
}

type Subscription struct {
	Author   string `json:"author"`
	AuthorID string `json:"authorId"`
}

func (s Subscription) Valid() bool { return ValidChannel(s.AuthorID) && ValidName(s.Author) }
