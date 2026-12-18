package gateway

import (
	"path"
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

func FuzzValidPath(f *testing.F) {
	for _, v := range []string{"index.html", "awesome/index.html", ".", "..", "x/../y", "/abs", `x\y`, "C:/x", "x//y", "\xff"} {
		f.Add(v)
	}
	f.Fuzz(func(t *testing.T, v string) {
		if !validPath(v) {
			return
		}
		if len(v) > 2048 || path.Clean(v) != v || path.IsAbs(v) || v == "." || v == ".." ||
			strings.HasPrefix(v, "../") || strings.ContainsAny(v, "\\:\x00\r\n") {
			t.Fatalf("accepted unsafe path %q", v)
		}
	})
}
