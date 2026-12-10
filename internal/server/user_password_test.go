package server

import (
	"io"
	"strings"
	"testing"
	"time"
)

func TestReadUserPasswordOpenPipe(t *testing.T) {
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	type result struct {
		password string
		err      error
	}
	done := make(chan result, 1)
	go func() {
		password, err := readUserPassword(r)
		done <- result{password, err}
	}()
	// Keep the writer open after supplying a newline, as Compose may do.
	go func() { _, _ = io.WriteString(w, "test media password\n") }()
	select {
	case got := <-done:
		if got.err != nil || got.password != "test media password" {
			t.Fatal("incorrect password or error")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("password reader waited for EOF after newline")
	}
}

func TestReadUserPasswordBounds(t *testing.T) {
	max := strings.Repeat("a", 1024)
	for _, tc := range []struct {
		name, input, want string
		invalid           bool
	}{
		{"LF", "test password\n", "test password", false},
		{"CRLF", "test password\r\n", "test password", false},
		{"EOF", "test password", "test password", false},
		{"spaces", " test password \n", " test password ", false},
		{"max", max + "\r\n", max, false},
		{"too long", max + "a\n", "", true},
		{"unbounded", strings.Repeat("a", 8192), "", true},
		{"short", "short\n", "", true},
		{"empty", "", "", true},
		{"NUL", "test password\x00\n", "", true},
		{"embedded CR", "test\rpassword\n", "", true},
		{"first line", "test password\nignored\n", "test password", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readUserPassword(strings.NewReader(tc.input))
			if (err != nil) != tc.invalid || got != tc.want {
				t.Fatal("unexpected password parsing result")
			}
		})
	}
}
