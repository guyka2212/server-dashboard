package osservice

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	psnet "github.com/shirou/gopsutil/v4/net"
)

// StopLeftover stops a copy of ServerDash that uses the address but is not
// the one that start and stop know about, for example one from "serverdash
// run". Otherwise the old website would stay after an update.
func StopLeftover(dataDir, listen string) error {
	pid := listener(listen)
	if pid == 0 || pid == runningPID(dataDir) || Installed() && pid == servicePID() {
		return nil
	}
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	args := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
	command := strings.Join(args, " ")
	if len(args) < 2 || !strings.HasPrefix(filepath.Base(args[0]), "serverdash") || args[1] != "run" {
		return fmt.Errorf("another program already uses %s: %s (process %d)", listen, command, pid)
	}
	if !sameFolder(folderOf(pid, args), dataDir) { // it has other accounts and settings
		return fmt.Errorf("another ServerDash with its own settings already uses %s: %s\nStop it with \"sudo kill %d\" and try again", listen, command, pid)
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return err
	}
	for range 100 {
		if listener(listen) != pid {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("an old ServerDash (process %d) did not stop", pid)
}

// listener returns the process that prevents listening at an address, or 0.
func listener(listen string) int {
	host, port, _ := net.SplitHostPort(listen)
	n, _ := strconv.Atoi(port)
	conns, err := psnet.Connections("tcp")
	if err != nil || n == 0 {
		return 0
	}
	any := func(h string) bool {
		ip := net.ParseIP(h)
		return h == "" || h == "*" || ip != nil && ip.IsUnspecified()
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	for _, c := range conns {
		if c.Status == "LISTEN" && int(c.Laddr.Port) == n && c.Pid > 0 && (any(host) || any(c.Laddr.IP) || c.Laddr.IP == host) {
			return int(c.Pid)
		}
	}
	return 0
}

func servicePID() int {
	b, _ := exec.Command("systemctl", "show", "--property=MainPID", "--value", "serverdash").Output()
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return pid
}

// folderOf returns the data folder that a running copy uses.
func folderOf(pid int, args []string) string {
	for i, a := range args {
		name, value, has := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if !strings.HasPrefix(a, "-") || name != "data-dir" {
			continue
		}
		if !has && i+1 < len(args) {
			value = args[i+1]
		}
		if !filepath.IsAbs(value) {
			dir, _ := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
			value = filepath.Join(dir, value)
		}
		return value
	}
	return DataDir()
}

func sameFolder(a, b string) bool {
	x, err := os.Stat(a)
	y, err2 := os.Stat(b)
	return err == nil && err2 == nil && os.SameFile(x, y)
}
