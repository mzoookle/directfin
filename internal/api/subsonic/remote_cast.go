package subsonic

import (
	"context"
	"errors"
)

// ResolveTrack returns metadata only for a stable remote track ID with a
// compatible audio format. The caller must authenticate first. Playback
// resolves the upstream URL again, so expiring upstream links never leave
// Directfin or become part of the receiver's signed URL.
func (p *RemoteMusic) ResolveTrack(ctx context.Context, id string) (RemoteTrack, error) {
	videoID, ok := remoteVideoID(id)
	if p == nil || !ok {
		return RemoteTrack{}, errors.New("remote track unavailable")
	}
	m, err := p.getSong(ctx, videoID)
	if err != nil {
		return RemoteTrack{}, err
	}
	title, _ := m["title"].(string)
	artist, _ := m["artist"].(string)
	album, _ := m["album"].(string)
	return RemoteTrack{ID: id, Title: title, Artist: artist, Album: album, Catalog: m["catalogSource"] == "ytmusicapi"}, nil
}
