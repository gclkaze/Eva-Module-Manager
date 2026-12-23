package utils

import (
	"bufio"
	"strings"
	"testing"
)

func TestReadPasswordFromStdinTakesOneLineEach(t *testing.T) {
	old, oldFlag := stdinLines, PasswordFromStdin
	t.Cleanup(func() { stdinLines, PasswordFromStdin = old, oldFlag })
	stdinLines = bufio.NewReader(strings.NewReader("first-pass\r\nsecond pass\nlast-without-newline"))
	PasswordFromStdin = true

	for _, want := range []string{"first-pass", "second pass", "last-without-newline"} {
		got, err := ReadPassword("ignored: ")
		if err != nil || got != want {
			t.Fatalf("got %q, %v; want %q", got, err, want)
		}
	}
	if _, err := ReadPassword("ignored: "); err == nil {
		t.Error("want an error when stdin has no more lines")
	}
}

func TestReadPasswordWithoutTheFlagNeedsATerminal(t *testing.T) {
	old := PasswordFromStdin
	t.Cleanup(func() { PasswordFromStdin = old })
	PasswordFromStdin = false
	if _, err := ReadPassword("x: "); err == nil {
		t.Error("want an error: the test's stdin is not a terminal")
	}
}
