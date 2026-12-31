package main

import "testing"

func TestHasOption(t *testing.T) {
	for _, c := range []struct {
		args []string
		want bool
	}{{nil, false}, {[]string{"-data-dir", "/x"}, false}, {[]string{"--data-dir=/x"}, false},
		{[]string{"-data-dir", "/x", "-listen", "y"}, true}, {[]string{"-insecure-http"}, true}} {
		if hasOption(c.args) != c.want {
			t.Errorf("%v", c.args)
		}
	}
}
