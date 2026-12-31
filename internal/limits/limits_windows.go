package limits

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/guyka2212/server-dashboard/internal/model"
)

var isProcessInJob = windows.NewLazySystemDLL("kernel32.dll").NewProc("IsProcessInJob")

const (
	jobCPURateControl = 15 // JobObjectCpuRateControlInformation
	cpuRateEnable     = 1
	cpuRateHardCap    = 4
)

type cpuRate struct{ flags, rate uint32 }

// Limiter applies limits. It keeps the job handles open.
type Limiter struct {
	mu   sync.Mutex
	jobs map[string]windows.Handle
}

// New returns a Limiter.
func New() *Limiter { return &Limiter{jobs: map[string]windows.Handle{}} }

// Persistent reports whether a limit survives without being applied again
// when the app starts new processes.
func Persistent(string) bool { return false }

func (l *Limiter) job(id string) (windows.Handle, error) {
	if h, ok := l.jobs[id]; ok {
		return h, nil
	}
	name, err := windows.UTF16PtrFromString(`Global\ServerDash-` + slug(id))
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateJobObject(nil, name) // opens it if it exists
	if err != nil {
		return 0, fmt.Errorf("create job object: %w", err)
	}
	l.jobs[id] = h
	return h, nil
}

// Apply enforces lim on a, lifting whatever prev limited and lim does not.
func (l *Limiter) Apply(a *model.App, lim, prev model.Limit) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	need := lim.CPUPercent > 0 || lim.MemoryBytes > 0
	if !need && prev.CPUPercent == 0 && prev.MemoryBytes == 0 {
		return nil
	}
	job, err := l.job(a.ID)
	if err != nil {
		return err
	}
	rate := cpuRate{}
	if lim.CPUPercent > 0 {
		rate = cpuRate{cpuRateEnable | cpuRateHardCap, uint32(min(max(lim.CPUPercent*100, 1), 10000))}
	}
	// Switching off a rate control that was never on is an error, so only do
	// it when there was one.
	if lim.CPUPercent > 0 || prev.CPUPercent > 0 {
		if _, err := windows.SetInformationJobObject(job, jobCPURateControl, uintptr(unsafe.Pointer(&rate)), uint32(unsafe.Sizeof(rate))); err != nil {
			return fmt.Errorf("set the CPU limit: %w", err)
		}
	}
	var ext windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if lim.MemoryBytes > 0 {
		ext.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_JOB_MEMORY
		ext.JobMemoryLimit = uintptr(lim.MemoryBytes)
	}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&ext)), uint32(unsafe.Sizeof(ext))); err != nil {
		return fmt.Errorf("set the memory limit: %w", err)
	}
	if !need {
		return nil
	}
	var errs []error
	for _, pid := range a.PIDs {
		if err := assign(job, uint32(pid)); err != nil {
			errs = append(errs, fmt.Errorf("limit process %d: %w", pid, err))
		}
	}
	return errors.Join(errs...)
}

func assign(job windows.Handle, pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_DUP_HANDLE, false, pid)
	if err == windows.ERROR_INVALID_PARAMETER {
		return nil // it exited meanwhile
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	var in int32
	if r, _, err := isProcessInJob.Call(uintptr(h), uintptr(job), uintptr(unsafe.Pointer(&in))); r == 0 {
		return err
	}
	if in != 0 {
		return nil
	}
	if err := windows.AssignProcessToJobObject(job, h); err != nil {
		return err
	}
	// A job loses its name with its last handle, although it keeps limiting.
	// Leaving a handle in the limited process keeps the name alive, so that
	// the limit can still be changed after the dashboard was restarted. The
	// handle only allows waiting, so the process cannot lift its own limit.
	var remote windows.Handle
	return windows.DuplicateHandle(windows.CurrentProcess(), job, h, &remote, windows.SYNCHRONIZE, false, 0)
}

// Stop shuts an app down.
func (l *Limiter) Stop(a *model.App) error {
	if a.Kind == model.KindWinService {
		m, err := mgr.Connect()
		if err != nil {
			return err
		}
		defer m.Disconnect()
		s, err := m.OpenService(a.Target)
		if err != nil {
			return err
		}
		defer s.Close()
		_, err = s.Control(svc.Stop)
		return err
	}
	var errs []error
	for _, pid := range a.PIDs {
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
		if err != nil {
			if err != windows.ERROR_INVALID_PARAMETER {
				errs = append(errs, err)
			}
			continue
		}
		errs = append(errs, windows.TerminateProcess(h, 1))
		windows.CloseHandle(h)
	}
	return errors.Join(errs...)
}
