// Package model holds the types shared between the collectors, the limiter and
// the web API.
package model

// Kinds of app. The kind decides how a limit is enforced.
const (
	KindSystemd     = "systemd"
	KindSystemdUser = "systemd-user"
	KindContainer   = "container"
	KindWinService  = "windows-service"
	KindProcess     = "process"
)

// Categories shown in the UI.
const (
	CatDatabase  = "database"
	CatWeb       = "web"
	CatApp       = "app"
	CatContainer = "container"
	CatSystem    = "system"
)

// GPU limit actions.
const (
	GPUWarn = "warn"
	GPUStop = "stop"
)

// Proc is one operating system process.
type Proc struct {
	PID, PPID int32
	Start     uint64 // start time, only used to detect PID reuse
	Name      string
	Exe       string
	Args      []string
	Cwd       string
	Cgroup    string // Linux only

	CPUSeconds float64
	CPUPercent float64 // percent of the whole machine
	RSS        uint64
	Shared     uint64
}

// Limit is what the user asked for. A zero value means "no limit".
type Limit struct {
	CPUPercent  float64 `json:"cpu_percent"` // percent of the whole machine
	MemoryBytes uint64  `json:"memory_bytes"`
	GPUPercent  float64 `json:"gpu_percent"`
	GPUMemory   uint64  `json:"gpu_memory_bytes"`
	GPUAction   string  `json:"gpu_action,omitempty"`
}

// Empty reports whether nothing is limited.
func (l Limit) Empty() bool {
	return l.CPUPercent == 0 && l.MemoryBytes == 0 && l.GPUPercent == 0 && l.GPUMemory == 0
}

// App is a group of processes the user thinks of as one thing: a website, a
// database, a container.
type App struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Label    string `json:"label,omitempty"` // the name the user chose
	Kind     string `json:"kind"`
	Category string `json:"category"`
	Detail   string `json:"detail"`
	// Target is what the limiter addresses: unit, container or service name.
	Target  string `json:"target,omitempty"`
	Runtime string `json:"-"` // docker or podman
	// Instance changes when a limit has to be applied again, for example when
	// a container is recreated under the same name.
	Instance string `json:"-"`

	PIDs    []int32        `json:"pids"`
	Ports   []uint32       `json:"ports"`
	PortIDs map[uint32]int `json:"port_ids,omitempty"` // by port, see "serverdash id list"
	Running bool           `json:"running"`
	Mine    bool           `json:"mine"`

	CPUPercent float64  `json:"cpu_percent"`
	Memory     uint64   `json:"memory_bytes"`
	GPUPercent *float64 `json:"gpu_percent"`
	GPUMemory  *uint64  `json:"gpu_memory_bytes"`

	Limitable  bool   `json:"limitable"`
	LimitNote  string `json:"limit_note,omitempty"`
	Limit      *Limit `json:"limit"`
	LimitError string `json:"limit_error,omitempty"`
}

// Title is the name to show.
func (a *App) Title() string {
	if a.Label != "" {
		return a.Label
	}
	return a.Name
}

// GPU is one graphics card. Pointers are nil when the driver does not say.
type GPU struct {
	Index       int      `json:"index"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Utilization *float64 `json:"utilization"`
	MemoryUsed  *uint64  `json:"memory_used"`
	MemoryTotal *uint64  `json:"memory_total"`
	Temperature *float64 `json:"temperature"`
	PowerDraw   *float64 `json:"power_draw"`
	PowerLimit  *float64 `json:"power_limit"`
	PowerMin    *float64 `json:"power_min"`
	PowerMax    *float64 `json:"power_max"`
}

// GPUUse is the GPU usage of one process.
type GPUUse struct {
	Percent *float64
	Memory  *uint64
}
