package server

import (
	"bufio"
	"errors"
	"io"
	"strings"
)

// Read exactly one bounded line, even when the writer keeps stdin open.
// Allow 1024 password bytes plus CRLF; a pipe ending in EOF also works.
func readUserPassword(in io.Reader) (string, error) {
	raw, err := bufio.NewReaderSize(in, 1027).ReadSlice('\n')
	if (err != nil && !errors.Is(err, io.EOF)) || len(raw) > 1026 {
		return "", errors.New("invalid password input")
	}
	password := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	if strings.ContainsAny(password, "\r\n\x00") {
		return "", errors.New("password must be a single line")
	}
	if len(password) < 12 || len(password) > 1024 {
		return "", errors.New("password must be 12–1024 bytes")
	}
	return password, nil
}
