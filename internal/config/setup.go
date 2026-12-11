package config

import "encoding/hex"

func validSetupToken(token string) bool {
	if len(token) != 64 {
		return false
	}
	b, err := hex.DecodeString(token)
	var nonzero byte
	for _, v := range b {
		nonzero |= v
	}
	clear(b)
	return err == nil && nonzero != 0
}
