package gpu

import (
	"sort"
	"strconv"
	"strings"

	"github.com/guyka2212/server-dashboard/internal/model"
)

// Windows publishes GPU usage as performance counters, for any vendor. The
// instance names look like
//
//	pid_1234_luid_0x00000000_0x0000C4F5_phys_0_eng_0_engtype_3D   (engine)
//	pid_1234_luid_0x00000000_0x0000C4F5_phys_0                    (process memory)
//	luid_0x00000000_0x0000C4F5_phys_0                             (card memory)
//
// combine turns those counters into cards and per-process usage. A card is as
// busy as its busiest engine, which is also what Task Manager shows.
func combine(engines, procMem, cardMem map[string]float64) ([]model.GPU, map[int32]model.GPUUse) {
	type engine struct{ card, eng string }
	perEngine := map[engine]float64{}
	perProc := map[int32]map[engine]float64{}
	for inst, v := range engines {
		pid, card, rest := splitInstance(inst)
		if card == "" {
			continue
		}
		e := engine{card, rest}
		perEngine[e] += v
		if pid > 0 {
			if perProc[pid] == nil {
				perProc[pid] = map[engine]float64{}
			}
			perProc[pid][e] += v
		}
	}
	busy := map[string]float64{}
	for e, v := range perEngine {
		busy[e.card] = min(max(busy[e.card], v), 100)
	}
	var ids []string
	memory := map[string]float64{}
	for inst, v := range cardMem {
		// The software renderer has no memory of its own; skip it.
		if _, card, _ := splitInstance(inst); card != "" && v > 0 {
			if _, seen := memory[card]; !seen {
				ids = append(ids, card)
			}
			memory[card] += v
		}
	}
	sort.Strings(ids)
	var cards []model.GPU
	for i, id := range ids {
		used, pct := uint64(memory[id]), busy[id]
		cards = append(cards, model.GPU{Index: i, ID: id, Name: "GPU " + strconv.Itoa(i), Utilization: &pct, MemoryUsed: &used})
	}
	use := map[int32]model.GPUUse{}
	for pid, es := range perProc {
		top := map[string]float64{}
		for e, v := range es {
			top[e.card] = min(max(top[e.card], v), 100)
		}
		sum := 0.0
		for _, v := range top {
			sum += v
		}
		sum /= float64(max(len(cards), 1))
		use[pid] = model.GPUUse{Percent: &sum}
	}
	for inst, v := range procMem {
		if pid, _, _ := splitInstance(inst); pid > 0 {
			u := use[pid]
			b := uint64(v)
			if u.Memory != nil {
				b += *u.Memory
			}
			u.Memory = &b
			use[pid] = u
		}
	}
	return cards, use
}

func splitInstance(s string) (pid int32, card, rest string) {
	if r, ok := strings.CutPrefix(s, "pid_"); ok {
		n, tail, _ := strings.Cut(r, "_")
		v, err := strconv.ParseInt(n, 10, 32)
		if err != nil {
			return 0, "", ""
		}
		pid, s = int32(v), tail
	}
	if !strings.HasPrefix(s, "luid_") {
		return pid, "", ""
	}
	if i := strings.Index(s, "_eng_"); i >= 0 {
		return pid, s[:i], s[i:]
	}
	return pid, s, ""
}
