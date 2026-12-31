package monitor

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/guyka2212/server-dashboard/internal/model"
	"github.com/guyka2212/server-dashboard/internal/store"
)

type fake struct {
	applies []model.Limit
	stopped int
	err     error
}

func (f *fake) Apply(_ *model.App, l, _ model.Limit) error {
	f.applies = append(f.applies, l)
	return f.err
}
func (f *fake) Stop(*model.App) error { f.stopped++; return nil }

func setup(t *testing.T) (*Monitor, *fake, *model.App) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fake{}
	m := New(st, f)
	a := &model.App{ID: "a", Name: "a", Kind: model.KindProcess, PIDs: []int32{1}, Running: true, Limitable: true, Memory: 100 << 20}
	m.snap = &Snapshot{Memory: Memory{Total: 8 << 30}, GPUs: []model.GPU{{}}, Apps: []*model.App{a}}
	return m, f, a
}

func TestSetLimit(t *testing.T) {
	m, f, _ := setup(t)
	var input InputError
	for _, l := range []model.Limit{{CPUPercent: 101}, {CPUPercent: -1}, {CPUPercent: math.NaN()}, {MemoryBytes: 1}, {MemoryBytes: 9 << 30},
		{GPUPercent: 50}, {GPUPercent: 200, GPUAction: "warn"}} {
		if err := m.SetLimit("a", l, false); !errors.As(err, &input) {
			t.Errorf("%+v: %v", l, err)
		}
	}
	if err := m.SetLimit("b", model.Limit{CPUPercent: 5}, false); err != ErrNotFound {
		t.Error(err)
	}
	low := model.Limit{MemoryBytes: 50 << 20}
	if err := m.SetLimit("a", low, false); err != ErrConfirm || len(f.applies) != 0 {
		t.Error(err, f.applies)
	}
	if err := m.SetLimit("a", low, true); err != nil || *m.find("a").Limit != low {
		t.Error(err)
	}
	f.err = errors.New("no")
	f.applies = nil
	if err := m.SetLimit("a", model.Limit{CPUPercent: 5}, false); err == nil || *m.find("a").Limit != low {
		t.Error("a failed change was kept")
	}
	if len(f.applies) != 2 || f.applies[1] != low {
		t.Errorf("not rolled back: %+v", f.applies)
	}
	f.err = nil
	if err := m.SetLimit("a", model.Limit{}, false); err != nil || m.find("a").Limit != nil {
		t.Error(err)
	}
}

func TestReconcile(t *testing.T) {
	m, f, a := setup(t)
	if err := m.SetLimit("a", model.Limit{CPUPercent: 5}, false); err != nil {
		t.Fatal(err)
	}
	f.applies = nil
	now := time.Now()
	tick := func(pids ...int32) *Snapshot {
		c := *a
		c.PIDs = pids
		s := &Snapshot{Apps: []*model.App{&c}}
		if pids == nil {
			s.Apps = nil
		}
		m.reconcile(s, now)
		return s
	}
	tick(1)
	if len(f.applies) != 0 {
		t.Error("applied again without need")
	}
	if tick(1, 2); len(f.applies) != 1 {
		t.Error("a new process was not limited")
	}
	if s := tick(); len(s.Apps) != 1 || s.Apps[0].Running || s.Apps[0].Limit == nil {
		t.Error("a stopped app disappeared together with its limit")
	}
	f.err = errors.New("no")
	if s := tick(3); s.Apps[0].LimitError != "no" || len(m.events) != 1 {
		t.Error("the error is not shown")
	}
	n := len(f.applies)
	if tick(3); len(f.applies) != n {
		t.Error("retried at once")
	}
	now = now.Add(time.Minute)
	if tick(3); len(f.applies) != n+1 {
		t.Error("never retried")
	}
}

func TestWatchGPU(t *testing.T) {
	m, f, a := setup(t)
	use := 80.0
	a.GPUPercent = &use
	a.Limit = &model.Limit{GPUPercent: 50, GPUAction: model.GPUWarn}
	now := time.Now()
	step := func(d time.Duration) { now = now.Add(d); m.watchGPU([]*model.App{a}, now) }
	step(0)
	step(5 * time.Second)
	if len(m.events) != 0 {
		t.Error("too early")
	}
	step(6 * time.Second)
	step(20 * time.Second)
	if len(m.events) != 1 || f.stopped != 0 {
		t.Errorf("events %v, stopped %d", m.events, f.stopped)
	}
	use = 10
	step(time.Second)
	use = 80
	a.Limit.GPUAction = model.GPUStop
	step(time.Second)
	step(11 * time.Second)
	if f.stopped != 1 {
		t.Error("not stopped")
	}
}
