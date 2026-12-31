package osservice

import (
	"errors"
	"net"
	"time"
)

// WaitFor waits until ServerDash answers. died is closed if it ends.
func WaitFor(listen string, died <-chan struct{}) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "localhost"
	}
	for range 50 {
		// Give a process that cannot use the port time to say so; otherwise
		// another program answering there would look like success.
		select {
		case <-died:
			return errors.New("ServerDash could not start:")
		case <-time.After(300 * time.Millisecond):
		}
		if c, err := net.DialTimeout("tcp", net.JoinHostPort(host, port), time.Second); err == nil {
			c.Close()
			return nil
		}
	}
	return errors.New("ServerDash was started but does not answer at " + listen + "; look in the system log for the reason")
}
