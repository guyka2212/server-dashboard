package shortcuts

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func checkUser(name string) error {
	u, err := user.Lookup(name)
	if err != nil {
		return InputError(fmt.Sprintf("There is no account %q on this server.", name))
	}
	if os.Geteuid() != 0 && u.Uid != strconv.Itoa(os.Geteuid()) {
		return InputError("ServerDash does not run as root, so it can only run commands as its own account.")
	}
	return nil
}

// shell returns the login shell of an account if it is one whose options are
// known, or else another one.
func shell(name string) string {
	b, _ := os.ReadFile("/etc/passwd")
	for _, line := range strings.Split(string(b), "\n") {
		if f := strings.Split(line, ":"); len(f) == 7 && f[0] == name {
			if base := filepath.Base(f[6]); base == "bash" || base == "zsh" {
				if _, err := os.Stat(f[6]); err == nil {
					return f[6]
				}
			}
		}
	}
	if _, err := os.Stat("/bin/bash"); err == nil {
		return "/bin/bash"
	}
	return "/bin/sh"
}

func command(s Shortcut, _ string, out *os.File) (*exec.Cmd, error) {
	if err := checkUser(s.User); err != nil {
		return nil, err
	}
	u, err := user.Lookup(s.User)
	if err != nil {
		return nil, err
	}
	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(u.Gid)
	if err1 != nil || err2 != nil {
		return nil, fmt.Errorf("the account %s has no usable number", s.User)
	}
	sh := shell(s.User)
	args := []string{sh, "-l"}
	if filepath.Base(sh) != "sh" {
		args = append(args, "-i") // tools like nvm are only set up for a shell that people use
	}
	// Later commands make no sense when an earlier one, such as cd, failed.
	args = append(args, "-c", "set -e\n"+s.Commands)
	attr := &syscall.SysProcAttr{Setsid: true}
	if os.Geteuid() == 0 {
		if err := out.Chown(uid, gid); err != nil {
			return nil, err
		}
		setpriv, err := exec.LookPath("setpriv")
		if _, e := os.Stat("/run/systemd/system"); e == nil && err == nil {
			// In a scope of its own it goes on when the service of ServerDash
			// restarts. systemd-run turns into the command, with the same PID.
			args = append([]string{"systemd-run", "--scope", "--quiet", "--collect", "--description=ServerDash shortcut " + s.ID, "--",
				setpriv, "--reuid=" + u.Uid, "--regid=" + u.Gid, "--init-groups", "--"}, args...)
		} else {
			groups, err := u.GroupIds()
			if err != nil {
				return nil, err
			}
			cred := &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid)}
			for _, g := range groups {
				if n, err := strconv.ParseUint(g, 10, 32); err == nil {
					cred.Groups = append(cred.Groups, uint32(n))
				}
			}
			attr.Credential = cred
		}
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.SysProcAttr = attr
	cmd.Dir = u.HomeDir
	if i, err := os.Stat(cmd.Dir); err != nil || !i.IsDir() {
		cmd.Dir = "/"
	}
	cmd.Env = []string{"HOME=" + u.HomeDir, "USER=" + s.User, "LOGNAME=" + s.User, "SHELL=" + sh, "LANG=C.UTF-8", "TERM=dumb",
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
	return cmd, nil
}

func stop(pid int, running func() bool) error {
	alive := func() bool { return running() || syscall.Kill(-pid, 0) == nil }
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		if err := syscall.Kill(-pid, sig); err != nil && err != syscall.ESRCH {
			return err
		}
		for range 100 {
			if !alive() {
				return nil
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	return fmt.Errorf("the commands could not be stopped")
}
