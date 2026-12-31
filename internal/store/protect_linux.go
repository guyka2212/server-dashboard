package store

import "os"

func protect(dir string) error { return os.Chmod(dir, 0o700) }
