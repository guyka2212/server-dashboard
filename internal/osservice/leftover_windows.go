package osservice

// StopLeftover has nothing to do: ServerDash is always a service on Windows.
func StopLeftover(string, string) error { return nil }
