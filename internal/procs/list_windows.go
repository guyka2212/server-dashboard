package procs

import (
	"unsafe"

	"github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/windows"

	"github.com/guyka2212/server-dashboard/internal/model"
)

var procMemInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

type memCounters struct {
	cb                                                 uint32
	pageFaults                                         uint32
	peakWorkingSet, workingSet                         uintptr
	quotaPeakPaged, quotaPaged, quotaPeakNon, quotaNon uintptr
	pagefile, peakPagefile                             uintptr
}

type static struct {
	start uint64
	proc  model.Proc
}

// Lister lists processes, remembering what does not change between calls.
type Lister struct{ cache map[int32]static }

// List returns all processes.
func (l *Lister) List() ([]*model.Proc, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	next := make(map[int32]static, len(l.cache))
	var out []*model.Proc
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == 0 {
			continue // the idle "process"
		}
		p := &model.Proc{PID: int32(e.ProcessID), PPID: int32(e.ParentProcessID), Name: windows.UTF16ToString(e.ExeFile[:])}
		out = append(out, p)
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, e.ProcessID)
		if err != nil {
			continue // protected; it is still listed by name
		}
		var created, exited, kernel, user windows.Filetime
		if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) == nil {
			p.Start = ticks(created)
			p.CPUSeconds = float64(ticks(kernel)+ticks(user)) / 1e7
		}
		var m memCounters
		m.cb = uint32(unsafe.Sizeof(m))
		if r, _, _ := procMemInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.cb)); r != 0 {
			p.RSS = uint64(m.workingSet)
		}
		s, ok := l.cache[p.PID]
		if !ok || s.start != p.Start {
			s = static{start: p.Start}
			buf := make([]uint16, 32768)
			n := uint32(len(buf))
			if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
				s.proc.Exe = windows.UTF16ToString(buf[:n])
			}
			gp := &process.Process{Pid: p.PID}
			s.proc.Args, _ = gp.CmdlineSlice()
			s.proc.Cwd, _ = gp.Cwd()
		}
		windows.CloseHandle(h)
		next[p.PID] = s
		p.Exe, p.Args, p.Cwd = s.proc.Exe, s.proc.Args, s.proc.Cwd
	}
	l.cache = next
	return out, nil
}

func ticks(f windows.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }

// Services maps process IDs to the running Windows services they host.
func Services() (map[int32][]WinService, error) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_ENUMERATE_SERVICE)
	if err != nil {
		return nil, err
	}
	defer windows.CloseServiceHandle(m)
	size := uint32(256 << 10)
	for {
		buf := make([]uint64, size/8+1) // uint64 keeps the structs aligned
		var needed, count uint32
		err = windows.EnumServicesStatusEx(m, windows.SC_ENUM_PROCESS_INFO, windows.SERVICE_WIN32, windows.SERVICE_ACTIVE,
			(*byte)(unsafe.Pointer(&buf[0])), uint32(len(buf)*8), &needed, &count, nil, nil)
		if err == windows.ERROR_MORE_DATA {
			size += needed + 4096
			continue
		}
		if err != nil {
			return nil, err
		}
		out := map[int32][]WinService{}
		if count > 0 {
			for _, s := range unsafe.Slice((*windows.ENUM_SERVICE_STATUS_PROCESS)(unsafe.Pointer(&buf[0])), count) {
				pid := int32(s.ServiceStatusProcess.ProcessId)
				if pid != 0 {
					out[pid] = append(out[pid], WinService{windows.UTF16PtrToString(s.ServiceName), windows.UTF16PtrToString(s.DisplayName)})
				}
			}
		}
		return out, nil
	}
}

// LocalUnit is only meaningful on Linux.
func LocalUnit(string) bool { return false }

// Elevated reports whether we run as administrator.
func Elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }
