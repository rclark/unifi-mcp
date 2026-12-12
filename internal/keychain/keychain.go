// Package keychain stores and reads generic passwords in the macOS login
// keychain. Items created by Set trust only the creating binary. Any other
// program that asks for the secret triggers a macOS approval prompt.
package keychain

import "errors"

var (
	// ErrNotFound means no item exists for the service/account.
	ErrNotFound = errors.New("keychain: item not found")
	// ErrDenied means access was refused at the macOS prompt.
	ErrDenied = errors.New("keychain: access denied at the macOS prompt")
	// ErrNoUI means macOS needed an approval prompt but had no GUI session to
	// show it in.
	ErrNoUI = errors.New("keychain: macOS needs approval but cannot show a prompt here; run `unifi-mcp keychain check` in Terminal on this Mac and click Always Allow")
	// ErrUnsupported means this build has no keychain support. Only macOS
	// builds with cgo have it.
	ErrUnsupported = errors.New("keychain: not supported in this build (macOS with cgo only)")
)
