package invidiousaccount

// History views are presentation and mutation scopes, never permissions.
const (
	HistoryVideo    = "video"
	HistoryMusic    = "music"
	HistoryCombined = "combined"
)

func ValidHistoryView(view string) bool {
	return view == HistoryVideo || view == HistoryMusic || view == HistoryCombined
}
