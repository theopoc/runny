package theme

import (
	"testing"

	"github.com/charmbracelet/colorprofile"
)

func TestTruncateStartKeepsTheEnd(t *testing.T) {
	th := New(Options{Profile: colorprofile.TrueColor})
	for _, tc := range []struct {
		value string
		width int
		want  string
	}{
		{"~/code/runny", 20, "~/code/runny"},
		{"~/code/runny", 8, th.Sym.Ellipsis + "e/runny"},
		{"~/code/runny", 1, "y"},
		{"~/code/runny", 0, ""},
	} {
		got := th.TruncateStart(tc.value, tc.width)
		if got != tc.want {
			t.Errorf("TruncateStart(%q, %d) = %q, want %q", tc.value, tc.width, got, tc.want)
		}
		if Width(got) > tc.width {
			t.Errorf("TruncateStart(%q, %d) is %d cells wide", tc.value, tc.width, Width(got))
		}
	}
}
