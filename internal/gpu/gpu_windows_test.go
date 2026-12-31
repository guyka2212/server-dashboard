package gpu

import (
	"os"
	"testing"
)

// Checks the counter plumbing with counters every Windows has.
func TestCounters(t *testing.T) {
	c, err := counters(`\Process(*)\ID Process`, `\No Such Thing(*)\Nope`)
	if err != nil {
		t.Fatal(err)
	}
	for _, pid := range c[0] {
		if pid == float64(os.Getpid()) {
			return
		}
	}
	t.Fatalf("our PID is not among %d instances", len(c[0]))
}
