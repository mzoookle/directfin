package library

// Music lives in the same immutable snapshot as video, but is not exposed by video adapters.
type Picture struct {
	Offset, Length int64
	MIME           string
	Rank           uint8
}
type Track struct {
	ID, AlbumID, ArtistID, Title, Artist, AlbumArtist, Album, Genre, Path, Cover string
	Picture                                                                      Picture
	MetadataReadFailed                                                           bool
	Compilation                                                                  bool
	SampleRate, Channels, BitDepth                                               int
	Size, Modified                                                               int64
	Year, Number, Disc, Duration, BitRate                                        int
}
type Album struct {
	ID, ArtistID, Name, Artist, Genre, Cover string
	Year, Duration                           int
	Modified                                 int64
	Tracks                                   []*Track
	PictureTrack                             *Track
}
type Artist struct {
	ID, Name string
	Albums   []*Album
}
type Music struct {
	Tracks  map[string]*Track
	Albums  map[string]*Album
	Artists map[string]*Artist
}
