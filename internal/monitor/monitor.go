// Package monitor samples the server, keeps limits in force and produces the
// snapshot the web page shows.
package monitor

import (
	"errors"
	"fmt"
	"log"
	"os"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	psnet "github.com/shirou/gopsutil/v4/net"

	"github.com/guyka2212/server-dashboard/internal/config"
	"github.com/guyka2212/server-dashboard/internal/gpu"
	"github.com/guyka2212/server-dashboard/internal/limits"
	"github.com/guyka2212/server-dashboard/internal/model"
	"github.com/guyka2212/server-dashboard/internal/procs"
	"github.com/guyka2212/server-dashboard/internal/store"
)

const (
	maxPoints    = 600 // in the charts
	retryLimit   = 30 * time.Second
	minMemory    = 16 << 20
	maxEventsLen = 50
)

// Host describes the machine.
type Host struct {
	Name     string `json:"name"`
	OS       string `json:"os"`
	CPU      string `json:"cpu"`
	Cores    int    `json:"cores"`
	Uptime   uint64 `json:"uptime"`
	Elevated bool   `json:"elevated"`
}

// CPU usage in percent.
type CPU struct {
	Total float64   `json:"total"`
	Cores []float64 `json:"cores"`
}

// Memory in bytes.
type Memory struct {
	Total     uint64 `json:"total"`
	Used      uint64 `json:"used"`
	SwapTotal uint64 `json:"swap_total"`
	SwapUsed  uint64 `json:"swap_used"`
}

// Point is one history sample.
type Point struct {
	Time   int64    `json:"t"`
	CPU    float64  `json:"cpu"`
	Memory float64  `json:"mem"`
	GPU    *float64 `json:"gpu"`
}

// Event is something the user should know about.
type Event struct {
	Time int64  `json:"time"`
	Text string `json:"text"`
}

// Snapshot is the state of the server at one moment.
type Snapshot struct {
	Time    int64        `json:"time"`
	Host    Host         `json:"host"`
	CPU     CPU          `json:"cpu"`
	Memory  Memory       `json:"memory"`
	GPUs    []model.GPU  `json:"gpus"`
	Apps    []*model.App `json:"apps"`
	Ports   []Port       `json:"ports"`
	History []Point      `json:"history"`
	Events  []Event      `json:"events"`
}

type cpuSample struct {
	start   uint64
	seconds float64
}

type applied struct {
	limit    model.Limit
	instance string
	pids     []int32
	at       time.Time
	err      string
}

// Limiter is implemented by limits.Limiter.
type Limiter interface {
	Apply(a *model.App, l, prev model.Limit) error
	Stop(a *model.App) error
}

// Monitor does the sampling. Create it with New.
type Monitor struct {
	// OwnPorts names ports that ServerDash itself uses for something. It may
	// be nil and must be set before Run.
	OwnPorts func() map[uint32]string

	conf    config.Config
	store   *store.Store
	limiter Limiter
	host    Host

	mu         sync.Mutex // guards the fields up to the next blank line
	snap       *Snapshot
	events     []Event
	gpus       []model.GPU
	gpuUse     map[int32]model.GPUUse
	containers map[string]procs.Container
	services   map[int32][]procs.WinService
	ports      map[int32][]uint32

	limitMu sync.Mutex // serialises everything that touches limits
	applied map[string]applied
	over    map[string]time.Time
	warned  map[string]bool

	portIDs      map[uint32]store.Port
	lookForPorts atomic.Int32 // how many more times to look soon

	lister   procs.Lister
	lastCPU  map[int32]cpuSample
	lastTime time.Time
	history  []Point
}

// New prepares a Monitor.
func New(st *store.Store, l Limiter, conf config.Config) *Monitor {
	m := &Monitor{conf: conf, store: st, limiter: l, applied: map[string]applied{}, over: map[string]time.Time{},
		warned: map[string]bool{}, lastCPU: map[int32]cpuSample{}}
	m.host = Host{OS: runtime.GOOS, Cores: runtime.NumCPU(), Elevated: procs.Elevated()}
	m.host.Name, _ = os.Hostname()
	if i, err := host.Info(); err == nil {
		m.host.OS = strings.TrimSpace(i.Platform + " " + i.PlatformVersion)
	}
	if i, err := cpu.Info(); err == nil && len(i) > 0 {
		m.host.CPU = strings.TrimSpace(i[0].ModelName)
	}
	return m
}

// Run samples until stop is closed.
func (m *Monitor) Run(stop <-chan struct{}) {
	if m.conf.GPU {
		m.restoreGPUPower()
	}
	cpu.Percent(0, true)
	cpu.Percent(0, false)
	m.sample(time.Now()) // baseline for per-process CPU usage
	ready := make(chan struct{})
	go func() {
		m.slow()
		close(ready)
		m.loop(stop, 6*time.Second, m.slow)
	}()
	// A website opens its port a moment after it starts. Look more often then,
	// so that it does not seem to have none.
	go m.loop(stop, time.Second, func() {
		if m.lookForPorts.Load() > 0 {
			m.lookForPorts.Add(-1)
			m.readPorts()
		}
	})
	// Without it apps lack their proper names, but Docker or Podman may take
	// many seconds to answer and the page should not have to wait for that.
	select {
	case <-ready:
	case <-time.After(2 * time.Second):
	}
	go func() {
		for m.conf.GPU {
			wait := m.refresh()
			if !m.readGPU() {
				wait = time.Minute // no card; look again in case a driver is installed
			}
			select {
			case <-stop:
				return
			case <-time.After(wait):
			}
		}
	}()
	// The page needs a second measurement; do not make it wait for long.
	select {
	case <-stop:
		return
	case <-time.After(time.Second):
		m.sample(time.Now())
	}
	m.loop(stop, m.refresh(), func() { m.sample(time.Now()) })
}

func (m *Monitor) refresh() time.Duration { return time.Duration(m.conf.RefreshSeconds) * time.Second }

func (m *Monitor) loop(stop <-chan struct{}, d time.Duration, f func()) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			f()
		}
	}
}

// slow collects what is expensive and rarely changes.
func (m *Monitor) slow() {
	containers := procs.Containers()
	services, err := procs.Services()
	if err != nil {
		log.Print("list services: ", err)
	}
	m.mu.Lock()
	m.containers, m.services = containers, services
	m.mu.Unlock()
	m.readPorts()
}

func (m *Monitor) readPorts() {
	ports := map[int32][]uint32{}
	if conns, err := psnet.Connections("tcp"); err == nil {
		for _, c := range conns {
			if c.Status == "LISTEN" && c.Pid > 0 && !slices.Contains(ports[c.Pid], c.Laddr.Port) {
				ports[c.Pid] = append(ports[c.Pid], c.Laddr.Port)
			}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ports = ports
}

func (m *Monitor) readGPU() bool {
	cards, use := gpu.Read()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gpus, m.gpuUse = cards, use
	return len(cards) > 0
}

func (m *Monitor) sample(now time.Time) {
	list, err := m.lister.List()
	if err != nil {
		log.Print("list processes: ", err)
		return
	}
	next := make(map[int32]cpuSample, len(list))
	elapsed := now.Sub(m.lastTime).Seconds()
	for _, p := range list {
		if old, ok := m.lastCPU[p.PID]; ok && old.start == p.Start && elapsed > 0 {
			p.CPUPercent = min(max(p.CPUSeconds-old.seconds, 0)/elapsed/float64(m.host.Cores)*100, 100)
		}
		next[p.PID] = cpuSample{p.Start, p.CPUSeconds}
	}
	first := m.lastTime.IsZero()
	for pid := range next {
		if _, known := m.lastCPU[pid]; !known && !first {
			m.lookForPorts.Store(8) // seconds
			break
		}
	}
	m.lastCPU, m.lastTime = next, now

	m.mu.Lock()
	ctx := &procs.Context{Windows: runtime.GOOS == "windows", Containers: m.containers, Services: m.services,
		Ports: m.ports, LocalUnit: procs.LocalUnit, SelfPID: int32(os.Getpid())}
	cards, use := m.gpus, m.gpuUse
	m.mu.Unlock()

	apps := procs.Group(list, ctx)
	addGPU(apps, cards, use)

	s := &Snapshot{Time: now.UnixMilli(), Host: m.host, GPUs: cards, Apps: apps}
	s.Host.Uptime, _ = host.Uptime()
	if c, err := cpu.Percent(0, true); err == nil {
		s.CPU.Cores = c
	}
	if c, err := cpu.Percent(0, false); err == nil && len(c) == 1 {
		s.CPU.Total = c[0]
	}
	if v, err := mem.VirtualMemory(); err == nil {
		// "Available" is what programs can still get; the rest is in use.
		s.Memory.Total, s.Memory.Used = v.Total, v.Total-min(v.Available, v.Total)
	}
	if v, err := mem.SwapMemory(); err == nil {
		s.Memory.SwapTotal, s.Memory.SwapUsed = v.Total, v.Used
	}
	if first {
		return // usage needs two samples; the next one is complete
	}
	pt := Point{Time: s.Time, CPU: s.CPU.Total}
	if s.Memory.Total > 0 {
		pt.Memory = float64(s.Memory.Used) / float64(s.Memory.Total) * 100
	}
	for _, g := range cards { // the busiest card
		if g.Utilization != nil && (pt.GPU == nil || *g.Utilization > *pt.GPU) {
			pt.GPU = g.Utilization
		}
	}
	m.remind(pt)
	s.History = m.history

	// The limits must be decorated and published in one go, or a change made
	// by the user in between would flicker back.
	m.limitMu.Lock()
	defer m.limitMu.Unlock()
	s.Ports = m.namePorts(s.Apps)
	m.reconcile(s, now)
	m.watchGPU(s.Apps, now)
	sort.SliceStable(s.Apps, func(i, j int) bool { return strings.ToLower(s.Apps[i].Title()) < strings.ToLower(s.Apps[j].Title()) })
	m.mu.Lock()
	m.snap = s
	m.mu.Unlock()
}

// remind adds a point to the history, but no more of them than a chart can
// show, and forgets old ones.
func (m *Monitor) remind(pt Point) {
	span := int64(m.conf.HistoryMinutes) * 60_000
	if n := len(m.history); n > 1 && pt.Time-m.history[n-2].Time <= span/maxPoints {
		m.history = append(slices.Clone(m.history[:n-1]), pt) // too close: replace the last one
	} else {
		m.history = append(m.history, pt)
	}
	old := 0
	for old < len(m.history)-1 && m.history[old].Time < pt.Time-span {
		old++
	}
	if old > 0 {
		m.history = slices.Clone(m.history[old:])
	}
}

func addGPU(apps []*model.App, cards []model.GPU, use map[int32]model.GPUUse) {
	if len(cards) == 0 || use == nil {
		return
	}
	for _, a := range apps {
		for _, pid := range a.PIDs {
			u, ok := use[pid]
			if !ok {
				continue
			}
			if u.Percent != nil {
				v := *u.Percent
				if a.GPUPercent != nil {
					v += *a.GPUPercent
				}
				a.GPUPercent = &v
			}
			if u.Memory != nil {
				v := *u.Memory
				if a.GPUMemory != nil {
					v += *a.GPUMemory
				}
				a.GPUMemory = &v
			}
		}
	}
}

// reconcile applies saved limits to new processes, recreated containers and
// apps that were started since, and copies the settings into the snapshot.
func (m *Monitor) reconcile(s *Snapshot, now time.Time) {
	saved := map[string]store.Saved{}
	visible := map[string]bool{}
	m.store.View(func(d *store.Data) {
		for k, v := range d.Limits {
			saved[k] = v
		}
		for k, v := range d.Visibility {
			visible[k] = v
		}
	})
	byID := map[string]*model.App{}
	for _, a := range s.Apps {
		byID[a.ID] = a
	}
	for id, sv := range saved {
		l := sv.Limit
		a := byID[id]
		if a == nil {
			// Keep it on the list, or the limit could not be removed.
			s.Apps = append(s.Apps, offline(id, sv))
			delete(m.applied, id)
			continue
		}
		a.Limit = &l
		if !a.Limitable {
			continue
		}
		was, ok := m.applied[id]
		same := ok && was.limit == l && was.instance == a.Instance &&
			(limits.Persistent(a.Kind) || reflect.DeepEqual(was.pids, a.PIDs))
		if !same || was.err != "" && now.Sub(was.at) > retryLimit {
			m.remember(a, l, m.limiter.Apply(a, l, model.Limit{}), now)
		}
		a.LimitError = m.applied[id].err
	}
	for _, a := range s.Apps {
		if v, ok := visible[a.ID]; ok {
			a.Mine = v
		}
		// The file has the last word.
		if named(m.conf.Hide, a) {
			a.Mine = false
		}
		if named(m.conf.Show, a) {
			a.Mine = true
		}
	}
}

func named(list []string, a *model.App) bool {
	return slices.ContainsFunc(list, func(s string) bool { return strings.EqualFold(s, a.Name) || strings.EqualFold(s, a.Title()) })
}

func offline(id string, sv store.Saved) *model.App {
	l := sv.Limit
	return &model.App{ID: id, Name: sv.Name, Kind: sv.Kind, Category: model.CatApp, Detail: "Not running", Target: sv.Target,
		Runtime: sv.Runtime, PIDs: []int32{}, Ports: []uint32{}, Mine: true, Limitable: true, Limit: &l}
}

func (m *Monitor) remember(a *model.App, l model.Limit, err error, now time.Time) {
	e := applied{limit: l, instance: a.Instance, pids: a.PIDs, at: now}
	if err != nil {
		e.err = err.Error()
		if m.applied[a.ID].err != e.err {
			m.event("Could not limit %s: %s", a.Title(), e.err)
		}
	}
	m.applied[a.ID] = e
}

// watchGPU warns about, or stops, apps that stay above their GPU limit.
func (m *Monitor) watchGPU(apps []*model.App, now time.Time) {
	for _, a := range apps {
		if a.Limit == nil {
			continue
		}
		why := ""
		if l := a.Limit.GPUPercent; l > 0 && a.GPUPercent != nil && *a.GPUPercent > l {
			why = fmt.Sprintf("%.0f%% GPU (limit %.0f%%)", *a.GPUPercent, l)
		}
		if l := a.Limit.GPUMemory; l > 0 && a.GPUMemory != nil && *a.GPUMemory > l {
			why = fmt.Sprintf("%d MB of GPU memory (limit %d MB)", *a.GPUMemory>>20, l>>20)
		}
		if why == "" {
			delete(m.over, a.ID)
			delete(m.warned, a.ID)
			continue
		}
		since, ok := m.over[a.ID]
		if !ok {
			m.over[a.ID] = now
			continue
		}
		if now.Sub(since) < time.Duration(m.conf.GPULimitSeconds)*time.Second {
			continue
		}
		if a.Limit.GPUAction == model.GPUStop && a.Limitable {
			delete(m.over, a.ID)
			if err := m.limiter.Stop(a); err != nil {
				m.event("%s uses %s but could not be stopped: %v", a.Title(), why, err)
			} else {
				m.event("Stopped %s: it used %s", a.Title(), why)
			}
		} else if !m.warned[a.ID] {
			m.warned[a.ID] = true
			m.event("%s uses %s", a.Title(), why)
		}
	}
}

func (m *Monitor) event(format string, args ...any) {
	e := Event{Time: time.Now().UnixMilli(), Text: fmt.Sprintf(format, args...)}
	log.Print(e.Text)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append([]Event{e}, m.events...)
	if len(m.events) > maxEventsLen {
		m.events = m.events[:maxEventsLen]
	}
}

// Snapshot returns the latest state, or nil right after the start.
func (m *Monitor) Snapshot() *Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.snap == nil {
		return nil
	}
	s := *m.snap
	s.Events = m.events
	return &s
}

// Errors the web API tells apart.
var (
	ErrNotFound = errors.New("This app is no longer there")
	// ErrConfirm asks the user to confirm a limit below the current usage.
	ErrConfirm = errors.New("This app already uses more memory than that. The system may kill it right away")
)

const errReadOnly = InputError("Changing limits is switched off in config.conf.")

// InputError is a mistake in the request.
type InputError string

func (e InputError) Error() string { return string(e) }

func (m *Monitor) find(id string) *model.App {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.snap == nil {
		return nil
	}
	for _, a := range m.snap.Apps {
		if a.ID == id {
			c := *a
			return &c
		}
	}
	return nil
}

// publish replaces one app in the current snapshot. Snapshots are being
// encoded concurrently, so the published one is never modified.
func (m *Monitor) publish(a *model.App) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := *m.snap
	s.Apps = slices.Clone(s.Apps)
	for i := range s.Apps {
		if s.Apps[i].ID == a.ID {
			s.Apps[i] = a
		}
	}
	m.snap = &s
}

func (m *Monitor) validate(l *model.Limit) error {
	s := m.Snapshot()
	if s == nil {
		return ErrNotFound
	}
	// Written this way round so that NaN is refused too.
	if !(l.CPUPercent == 0 || l.CPUPercent >= 1 && l.CPUPercent <= 100) {
		return InputError("The CPU limit must be between 1 and 100 percent.")
	}
	if l.MemoryBytes != 0 && (l.MemoryBytes < minMemory || l.MemoryBytes > s.Memory.Total) {
		return InputError("The RAM limit must be between 16 MB and the RAM of this server.")
	}
	if !(l.GPUPercent == 0 || l.GPUPercent >= 1 && l.GPUPercent <= 100) {
		return InputError("The GPU limit must be between 1 and 100 percent.")
	}
	if l.GPUMemory > 1<<50 {
		return InputError("The GPU memory limit is too large.")
	}
	if l.GPUPercent == 0 && l.GPUMemory == 0 {
		l.GPUAction = ""
		return nil
	}
	if len(s.GPUs) == 0 {
		return InputError("No GPU was found on this server.")
	}
	if l.GPUAction != model.GPUWarn && l.GPUAction != model.GPUStop {
		return InputError("Choose what happens when the GPU limit is exceeded.")
	}
	return nil
}

// SetLimit applies and saves a limit. An empty limit removes it.
func (m *Monitor) SetLimit(id string, l model.Limit, force bool) error {
	if !m.conf.AllowLimits {
		return errReadOnly
	}
	if err := m.validate(&l); err != nil {
		return err
	}
	m.limitMu.Lock()
	defer m.limitMu.Unlock()
	a := m.find(id)
	if a == nil {
		return ErrNotFound
	}
	if !a.Limitable && !l.Empty() {
		return InputError(a.LimitNote)
	}
	var prev model.Limit
	if a.Limit != nil {
		prev = *a.Limit
	}
	if a.Running && l.MemoryBytes > 0 && l.MemoryBytes < a.Memory && l.MemoryBytes != prev.MemoryBytes && !force {
		return ErrConfirm
	}
	if err := m.limiter.Apply(a, l, prev); err != nil {
		gone := !a.Running && l.Empty() // removing the limit of something deleted
		if !gone {
			m.limiter.Apply(a, prev, l) // undo what did work
			return err
		}
	}
	err := m.store.Update(func(d *store.Data) {
		if l.Empty() {
			delete(d.Limits, id)
		} else {
			d.Limits[id] = store.Saved{Name: a.Title(), Kind: a.Kind, Target: a.Target, Runtime: a.Runtime, Limit: l}
		}
	})
	if err != nil {
		return fmt.Errorf("the limit is active but could not be saved: %w", err)
	}
	delete(m.over, id)
	delete(m.warned, id)
	a.LimitError = ""
	if l.Empty() {
		a.Limit = nil
		delete(m.applied, id)
	} else {
		a.Limit = &l
		m.applied[id] = applied{limit: l, instance: a.Instance, pids: a.PIDs, at: time.Now()}
	}
	m.publish(a)
	return nil
}

// SetMine moves an app in or out of the "my apps" list.
func (m *Monitor) SetMine(id string, mine bool) error {
	if a := m.find(id); a != nil && (named(m.conf.Hide, a) || named(m.conf.Show, a)) {
		return InputError("This app is listed under hide or show in config.conf. Change it there.")
	}
	m.limitMu.Lock()
	defer m.limitMu.Unlock()
	a := m.find(id)
	if a == nil {
		return ErrNotFound
	}
	if err := m.store.Update(func(d *store.Data) { d.Visibility[id] = mine }); err != nil {
		return err
	}
	a.Mine = mine
	m.publish(a)
	return nil
}

// SetGPUPower caps the power draw of a card.
func (m *Monitor) SetGPUPower(id string, watts float64) error {
	if !m.conf.AllowLimits {
		return errReadOnly
	}
	m.mu.Lock()
	var card *model.GPU
	for i := range m.gpus {
		if m.gpus[i].ID == id {
			c := m.gpus[i]
			card = &c
		}
	}
	m.mu.Unlock()
	if card == nil || card.PowerMin == nil || card.PowerMax == nil {
		return InputError("The power of this GPU cannot be limited.")
	}
	if !(watts >= *card.PowerMin && watts <= *card.PowerMax) {
		return InputError(fmt.Sprintf("The power limit must be between %.0f and %.0f watts.", *card.PowerMin, *card.PowerMax))
	}
	if err := gpu.SetPower(id, watts); err != nil {
		return err
	}
	return m.store.Update(func(d *store.Data) { d.GPUPower[id] = watts })
}

// restoreGPUPower sets power limits again, as cards forget them on reboot.
func (m *Monitor) restoreGPUPower() {
	saved := map[string]float64{}
	m.store.View(func(d *store.Data) {
		for k, v := range d.GPUPower {
			saved[k] = v
		}
	})
	for id, w := range saved {
		if err := gpu.SetPower(id, w); err != nil {
			m.event("Could not restore the GPU power limit: %v", err)
		}
	}
}
