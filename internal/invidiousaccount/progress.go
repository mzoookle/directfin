package invidiousaccount

// Progress is independent of the legacy ordered video-ID history response.
// Lease is returned only by start; Sequence prevents reordered writes.
type Progress struct {
	PositionMS int64  `json:"positionMs"`
	DurationMS int64  `json:"durationMs"`
	Lease      string `json:"lease,omitempty"`
	Sequence   int64  `json:"sequence,omitempty"`
}
