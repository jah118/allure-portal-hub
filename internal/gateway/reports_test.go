package gateway

import (
	"strings"
	"testing"
)

func TestValidPath(t *testing.T) {
	for _, ok := range []string{"index.html", "awesome/index.html", "a/b.c/d-e_f"} {
		if !validPath(ok) {
			t.Errorf("rejected %q", ok)
		}
	}
	for _, bad := range []string{"", ".", "..", "../x", "x/..", "x/./y", "/abs", "x//y", "x/", `x\y`, "C:/x",
		"x\x00y", "x\ny", "x\ry", strings.Repeat("a", 2049)} {
		if validPath(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
}
