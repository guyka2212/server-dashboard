package osservice

import "errors"

// Background is only needed on systems without services.
func Background([]string, string, string, bool) (bool, error) {
	return false, errors.New("not supported")
}
