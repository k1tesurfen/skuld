// Package secrets stores the Notion token in the macOS login Keychain via /usr/bin/security.
// Item: generic password, service "skuld", account "notion".
package secrets

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

const (
	service  = "skuld"
	account  = "notion"
	security = "/usr/bin/security"
)

// ErrNotFound means there is no token in the Keychain.
var ErrNotFound = errors.New("no Notion token in the Keychain — run `skuld login`")

var validToken = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// GetToken returns the stored token.
func GetToken() (string, error) {
	out, err := exec.Command(security, "find-generic-password", "-s", service, "-a", account, "-w").Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 44 { // errSecItemNotFound
			return "", ErrNotFound
		}
		return "", fmt.Errorf("read token from Keychain: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// SetToken stores (or replaces) the token. It is passed on stdin of `security -i`, so it never
// shows up in the process list.
func SetToken(token string) error {
	if !validToken.MatchString(token) {
		return errors.New("token contains unexpected characters")
	}
	cmd := exec.Command(security, "-i")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s %s -a %s -l \"skuld Notion token\" -w %s\n", service, account, token))
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil || strings.Contains(out.String(), "rror") {
		return fmt.Errorf("store token in Keychain: %v %s", err, strings.TrimSpace(out.String()))
	}
	return nil
}

// DeleteToken removes the token. A missing item is not an error.
func DeleteToken() error {
	err := exec.Command(security, "delete-generic-password", "-s", service, "-a", account).Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 44 {
		return nil
	}
	return err
}
