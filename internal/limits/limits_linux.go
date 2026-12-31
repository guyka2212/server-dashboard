package limits

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/guyka2212/server-dashboard/internal/model"
	"github.com/guyka2212/server-dashboard/internal/procs"
)

const cgroupRoot = "/sys/fs/cgroup"

// Limiter applies limits.
type Limiter struct{}

// New returns a Limiter.
func New() *Limiter { return &Limiter{} }

// Persistent reports whether a limit survives without being applied again
// when the app starts new processes.
func Persistent(kind string) bool { return kind == model.KindSystemd || kind == model.KindContainer }

// Apply enforces l on a. prev is the limit that was in force before; what it
// limited and l does not is lifted.
func (*Limiter) Apply(a *model.App, l, prev model.Limit) error {
	switch a.Kind {
	case model.KindSystemd:
		return applyUnit(a.Target, l, prev)
	case model.KindContainer:
		return applyContainer(a, l, prev)
	case model.KindProcess:
		return applyProcs(a, l, prev)
	}
	return errors.New("this kind of app cannot be limited")
}

func cores(percent float64) float64 { return percent / 100 * float64(runtime.NumCPU()) }

func applyUnit(unit string, l, prev model.Limit) error {
	var set, drop []string
	if l.CPUPercent > 0 {
		set = append(set, fmt.Sprintf("CPUQuota=%.2f%%", max(cores(l.CPUPercent)*100, 1)))
	} else if prev.CPUPercent > 0 {
		set = append(set, "CPUQuota=")
		drop = append(drop, "50-CPUQuota.conf")
	}
	if l.MemoryBytes > 0 {
		set = append(set, fmt.Sprintf("MemoryMax=%d", l.MemoryBytes))
	} else if prev.MemoryBytes > 0 {
		set = append(set, "MemoryMax=infinity")
		drop = append(drop, "50-MemoryMax.conf")
	}
	if len(set) == 0 {
		return nil
	}
	if err := run("systemctl", append([]string{"set-property", "--", unit}, set...)...); err != nil {
		return err
	}
	if len(drop) == 0 {
		return nil
	}
	// Take our overrides away again, so that limits the administrator wrote
	// in the unit file come back into force.
	for _, f := range drop {
		err := os.Remove(filepath.Join("/etc/systemd/system.control", unit+".d", f))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return run("systemctl", "daemon-reload")
}

func applyContainer(a *model.App, l, prev model.Limit) error {
	args := []string{"update"}
	// Neither tool can remove a limit from a running container, so lifting it
	// means allowing the whole machine.
	if l.CPUPercent > 0 {
		args = append(args, fmt.Sprintf("--cpus=%.2f", max(cores(l.CPUPercent), 0.01)))
	} else if prev.CPUPercent > 0 {
		args = append(args, fmt.Sprintf("--cpus=%d", runtime.NumCPU()))
	}
	if l.MemoryBytes > 0 {
		args = append(args, fmt.Sprintf("--memory=%d", l.MemoryBytes), "--memory-swap=-1")
	} else if prev.MemoryBytes > 0 {
		var si syscall.Sysinfo_t
		if err := syscall.Sysinfo(&si); err != nil {
			return err
		}
		args = append(args, fmt.Sprintf("--memory=%d", uint64(si.Totalram)*uint64(si.Unit)), "--memory-swap=-1")
	}
	if len(args) == 1 {
		return nil
	}
	return run(a.Runtime, append(args, a.Target)...)
}

func write(value string, elem ...string) error {
	f, err := os.OpenFile(filepath.Join(elem...), os.O_WRONLY, 0) // never create
	if err != nil {
		return err
	}
	_, err = f.WriteString(value)
	return errors.Join(err, f.Close())
}

// cgroupDirs returns the control group directories of one app, by controller.
func cgroupDirs(name string) (cpu, mem string, v2 bool) {
	if _, err := os.Stat(cgroupRoot + "/cgroup.controllers"); err == nil {
		d := filepath.Join(cgroupRoot, procs.CgroupDir, name)
		return d, d, true
	}
	return filepath.Join(cgroupRoot, "cpu", procs.CgroupDir, name), filepath.Join(cgroupRoot, "memory", procs.CgroupDir, name), false
}

func applyProcs(a *model.App, l, prev model.Limit) error {
	cpu, mem, v2 := cgroupDirs(slug(a.ID))
	needCPU, needMem := l.CPUPercent > 0, l.MemoryBytes > 0
	if v2 && (needCPU || needMem) {
		if err := os.MkdirAll(filepath.Dir(cpu), 0o755); err != nil {
			return err
		}
		for _, d := range []string{cgroupRoot, filepath.Dir(cpu)} {
			if err := write("+cpu +memory", d, "cgroup.subtree_control"); err != nil {
				return fmt.Errorf("enable cgroup controllers: %w", err)
			}
		}
	}
	if needCPU {
		if err := os.MkdirAll(cpu, 0o755); err != nil {
			return err
		}
	}
	if needMem {
		if err := os.MkdirAll(mem, 0o755); err != nil {
			return err
		}
	}
	const period = 100_000 // microseconds
	quota := max(int64(cores(l.CPUPercent)*period), 1000)
	exists := func(d string) bool { _, err := os.Stat(d); return err == nil }
	if exists(cpu) && (needCPU || prev.CPUPercent > 0) {
		var err error
		switch {
		case v2 && needCPU:
			err = write(fmt.Sprintf("%d %d", quota, period), cpu, "cpu.max")
		case v2:
			err = write("max", cpu, "cpu.max")
		case needCPU:
			err = write(strconv.Itoa(period), cpu, "cpu.cfs_period_us")
			if err == nil {
				err = write(strconv.FormatInt(quota, 10), cpu, "cpu.cfs_quota_us")
			}
		default:
			err = write("-1", cpu, "cpu.cfs_quota_us")
		}
		if err != nil {
			return fmt.Errorf("set the CPU limit: %w", err)
		}
	}
	if exists(mem) && (needMem || prev.MemoryBytes > 0) {
		file, none := "memory.max", "max"
		if !v2 {
			file, none = "memory.limit_in_bytes", "-1"
		}
		value := none
		if needMem {
			value = strconv.FormatUint(l.MemoryBytes, 10)
		}
		if err := write(value, mem, file); err != nil {
			return fmt.Errorf("set the memory limit: %w", err)
		}
	}
	if needCPU {
		if err := move(a.PIDs, cpu); err != nil {
			return err
		}
	}
	if needMem && (mem != cpu || !needCPU) {
		if err := move(a.PIDs, mem); err != nil {
			return err
		}
	}
	return nil
}

// move puts the processes that are not there yet into a control group.
func move(pids []int32, dir string) error {
	b, err := os.ReadFile(filepath.Join(dir, "cgroup.procs"))
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, p := range strings.Fields(string(b)) {
		have[p] = true
	}
	for _, pid := range pids {
		p := strconv.Itoa(int(pid))
		if have[p] {
			continue
		}
		if err := write(p, dir, "cgroup.procs"); err != nil && !errors.Is(err, syscall.ESRCH) {
			return fmt.Errorf("limit process %s: %w", p, err)
		}
	}
	return nil
}

// Stop shuts an app down in the way its manager expects.
func (*Limiter) Stop(a *model.App) error {
	switch a.Kind {
	case model.KindSystemd:
		return run("systemctl", "stop", "--", a.Target)
	case model.KindContainer:
		return run(a.Runtime, "stop", a.Target)
	}
	var errs []error
	for _, pid := range a.PIDs {
		if err := syscall.Kill(int(pid), syscall.SIGTERM); err != nil && err != syscall.ESRCH {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
