package gpu

import (
	"fmt"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/guyka2212/server-dashboard/internal/model"
)

var (
	pdh             = windows.NewLazySystemDLL("pdh.dll")
	pdhOpenQuery    = pdh.NewProc("PdhOpenQueryW")
	pdhAddCounter   = pdh.NewProc("PdhAddEnglishCounterW")
	pdhCollect      = pdh.NewProc("PdhCollectQueryData")
	pdhGetArray     = pdh.NewProc("PdhGetFormattedCounterArrayW")
	pdhCloseQuery   = pdh.NewProc("PdhCloseQuery")
	pdhFmtDouble    = uintptr(0x200)
	pdhNoCap100     = uintptr(0x8000)
	pdhMoreData     = uintptr(0x800007D2)
	pdhCStatusValid = uint32(0)
	pdhCStatusNew   = uint32(1)
)

type pdhItem struct {
	name   *uint16
	status uint32
	_      uint32
	value  float64
}

// counters reads wildcard performance counters; one that does not exist on
// this machine yields an empty map.
func counters(paths ...string) ([]map[string]float64, error) {
	var q uintptr
	if r, _, _ := pdhOpenQuery.Call(0, 0, uintptr(unsafe.Pointer(&q))); r != 0 {
		return nil, fmt.Errorf("PdhOpenQuery: %#x", r)
	}
	defer pdhCloseQuery.Call(q)
	handles := make([]uintptr, len(paths))
	any := false
	for i, p := range paths {
		u, err := windows.UTF16PtrFromString(p)
		if err != nil {
			return nil, err
		}
		if r, _, _ := pdhAddCounter.Call(q, uintptr(unsafe.Pointer(u)), 0, uintptr(unsafe.Pointer(&handles[i]))); r != 0 {
			handles[i] = 0
		} else {
			any = true
		}
	}
	out := make([]map[string]float64, len(paths))
	if !any {
		return out, nil
	}
	pdhCollect.Call(q)
	time.Sleep(time.Second) // percentages need two samples
	if r, _, _ := pdhCollect.Call(q); r != 0 {
		return out, nil // no instances
	}
	for i, h := range handles {
		out[i] = map[string]float64{}
		if h == 0 {
			continue
		}
		var buf []uint64
		var size, count uint32
		r := pdhMoreData
		for try := 0; try < 4 && r == pdhMoreData; try++ {
			var first uintptr
			if size > 0 {
				buf = make([]uint64, size/8+1)
				first = uintptr(unsafe.Pointer(&buf[0]))
			}
			r, _, _ = pdhGetArray.Call(h, pdhFmtDouble|pdhNoCap100, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), first)
		}
		if r != 0 || count == 0 || len(buf) == 0 {
			continue
		}
		for _, it := range unsafe.Slice((*pdhItem)(unsafe.Pointer(&buf[0])), count) {
			if it.status == pdhCStatusValid || it.status == pdhCStatusNew {
				out[i][windows.UTF16PtrToString(it.name)] += it.value
			}
		}
	}
	return out, nil
}

// Read returns the cards and the usage per process.
func Read() ([]model.GPU, map[int32]model.GPUUse) {
	var cards []model.GPU
	var use map[int32]model.GPUUse
	c, err := counters(`\GPU Engine(*)\Utilization Percentage`, `\GPU Process Memory(*)\Dedicated Usage`,
		`\GPU Adapter Memory(*)\Dedicated Usage`)
	if err == nil {
		cards, use = combine(c[0], c[1], c[2])
	}
	// nvidia-smi knows more about the card itself (name, power, heat).
	if nv, nvUse, ok := nvidia(); ok {
		cards = nv
		if len(use) == 0 {
			use = nvUse
		}
	}
	return cards, use
}
