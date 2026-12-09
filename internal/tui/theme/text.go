package theme

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Width returns the number of terminal cells a string occupies, ignoring ANSI
// escape sequences.
func Width(value string) int {
	return ansi.StringWidth(value)
}

// Truncate shortens value to at most width cells, ending it with the theme
// ellipsis when something was cut. ANSI styling is preserved.
func (th *Theme) Truncate(value string, width int) string {
	if width <= 0 {
		return ""
	}
	if ansi.StringWidth(value) <= width {
		return value
	}
	tail := th.Sym.Ellipsis
	if ansi.StringWidth(tail) > width {
		tail = ""
	}
	return ansi.Truncate(value, width, tail)
}

// TruncateStart shortens value to at most width cells by dropping its start,
// which keeps the end of a path readable. The theme ellipsis marks the cut.
func (th *Theme) TruncateStart(value string, width int) string {
	if width <= 0 {
		return ""
	}
	valueWidth := ansi.StringWidth(value)
	if valueWidth <= width {
		return value
	}
	head := th.Sym.Ellipsis
	if ansi.StringWidth(head) >= width {
		head = ""
	}
	return ansi.TruncateLeft(value, valueWidth-width+ansi.StringWidth(head), head)
}

// Fit truncates value to width cells and pads it on the right, so the result
// is exactly width cells wide.
func (th *Theme) Fit(value string, width int) string {
	return PadRight(th.Truncate(value, width), width)
}

// FitLeft truncates value to width cells and pads it on the left.
func (th *Theme) FitLeft(value string, width int) string {
	return PadLeft(th.Truncate(value, width), width)
}

// PadRight pads value with spaces on the right up to width cells.
func PadRight(value string, width int) string {
	if missing := width - ansi.StringWidth(value); missing > 0 {
		return value + strings.Repeat(" ", missing)
	}
	return value
}

// PadLeft pads value with spaces on the left up to width cells.
func PadLeft(value string, width int) string {
	if missing := width - ansi.StringWidth(value); missing > 0 {
		return strings.Repeat(" ", missing) + value
	}
	return value
}

// Center pads value with spaces on both sides up to width cells.
func Center(value string, width int) string {
	missing := width - ansi.StringWidth(value)
	if missing <= 0 {
		return value
	}
	left := missing / 2
	return strings.Repeat(" ", left) + value + strings.Repeat(" ", missing-left)
}

// Gap returns n spaces; n should be a step of the spacing scale.
func Gap(n int) string {
	return strings.Repeat(" ", max(0, n))
}

// Indent prefixes value with one Space2 indent.
func Indent(value string) string {
	return Gap(Space2) + value
}

// Join joins non-empty parts with the theme's inline separator, rendered in
// the subtle text style.
func (th *Theme) Join(parts ...string) string {
	kept := parts[:0:0]
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, th.Text.Subtle.Render(th.Sym.Sep()))
}

// Between places left and right at both ends of a width-cell line, truncating
// left first when they do not fit.
func (th *Theme) Between(left, right string, width int) string {
	rightWidth := ansi.StringWidth(right)
	if rightWidth == 0 {
		return th.Fit(left, width)
	}
	leftWidth := width - rightWidth - Space2
	if leftWidth < 1 {
		return th.Fit(left, width)
	}
	return th.Fit(left, leftWidth) + Gap(Space2) + right
}
