package osservice

import (
	"slices"
	"testing"
)

func TestQuote(t *testing.T) {
	args := []string{"run", "-listen", "0.0.0.0:8787", `a "b" \c 100% $x`, ""}
	line := ""
	for _, a := range args {
		line += " " + quote(a)
	}
	if got := unquote(line); !slices.Equal(got, args) {
		t.Errorf("%q", got)
	}
}
