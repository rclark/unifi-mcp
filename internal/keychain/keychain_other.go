//go:build !darwin || !cgo

package keychain

// Get is unavailable in this build.
func Get(service, account string) (string, error) { return "", ErrUnsupported }

// Set is unavailable in this build.
func Set(service, account, label, secret string) error { return ErrUnsupported }

// Delete is unavailable in this build.
func Delete(service, account string) error { return ErrUnsupported }
