package utils

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/term"
)

// PasswordFromStdin (the --password-stdin flag) makes ReadPassword take each password as one line
// of standard input, so a script or a test can feed it. The flag carries no password itself.
var PasswordFromStdin bool

var stdinLines = bufio.NewReader(os.Stdin)

func ReadPassword(prompt string) (string, error) {
	if PasswordFromStdin {
		line, err := stdinLines.ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("no password on stdin")
		}
		return strings.TrimSpace(line), nil
	}

	fd := int(os.Stdin.Fd())

	if !term.IsTerminal(fd) {
		return "", errors.New(
			"stdin is not a terminal; use --password-stdin",
		)
	}

	fmt.Fprint(os.Stderr, prompt)
	pwd, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)

	pwds := string(pwd)
	pwds = strings.TrimSpace(pwds)
	return pwds, err
}
