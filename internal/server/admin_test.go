package server

import "strconv"

func adminRevision(revision int64) string { return strconv.FormatInt(revision, 10) }
