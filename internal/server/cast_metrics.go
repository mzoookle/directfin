package server

import "strings"

// Classify the new capability paths without incorporating resource IDs or
// credentials into metric labels. Invalid/unknown shapes remain other.
func castRouteFamily(path string) string {
	tail, ok := strings.CutPrefix(path, "/browse/cast-receiver/")
	if !ok {
		return "other"
	}
	parts := strings.Split(tail, "/")
	if len(parts) < 2 || parts[1] == "" {
		return "other"
	}
	switch parts[0] {
	case "movie", "episode":
		if len(parts) == 3 && parts[2] != "" {
			return "video"
		}
	case "local-audio", "remote-audio":
		if len(parts) == 2 {
			return "audio"
		}
	case "local-artwork", "remote-artwork":
		if len(parts) == 2 {
			return "image"
		}
	}
	return "other"
}
