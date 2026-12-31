package osservice

import "errors"

// SavedArgs is only needed on systems without services.
func SavedArgs(string) []string { return nil }

// Background is only needed on systems without services.
func Background([]string, string, string) (bool, error) {
	return false, errors.New("not supported")
}
