package cmd

// Terminal input helpers.

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

// readSecret reads a secret from a terminal without echo. From piped stdin it
// reads one line. Prompts go to stderr.
func readSecret(prompt string) (string, error) {
	fd := int(os.Stdin.Fd())
	var raw string
	if term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, prompt)
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", fmt.Errorf("reading key: %w", err)
		}
		raw = string(b)
	} else {
		line, err := bufio.NewReader(io.LimitReader(os.Stdin, 4096)).ReadString('\n')
		if err != nil && err != io.EOF {
			return "", fmt.Errorf("reading key from stdin: %w", err)
		}
		raw = line
	}
	return cleanKey(raw)
}

// cleanKey trims an API key. It rejects an empty key and a key that contains whitespace.
func cleanKey(raw string) (string, error) {
	secret := strings.TrimSpace(raw)
	if secret == "" {
		return "", errors.New("no key entered")
	}
	if strings.ContainsAny(secret, " \t\r\n") {
		return "", errors.New("key contains whitespace; paste only the key")
	}
	return secret, nil
}
