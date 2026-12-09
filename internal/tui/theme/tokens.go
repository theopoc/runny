package theme

import (
	"image/color"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// Spacing scale, in terminal cells. Every gap, indent and padding in the TUI
// uses one of these four steps.
const (
	Space0 = 0
	Space1 = 1
	Space2 = 2
	Space4 = 4
)

// Layout breakpoints and limits, in terminal cells.
const (
	// MinWidth and MinHeight are the smallest supported terminal size; below
	// them the TUI shows the "terminal too small" screen.
	MinWidth  = 60
	MinHeight = 20
	// BreakNarrow is the width below which labels use their shortest form.
	BreakNarrow = 70
	// BreakCompact is the width below which the layout shows a single panel.
	BreakCompact = 100
	// ModalMinWidth and ModalMaxWidth bound floating modal boxes.
	ModalMinWidth = 52
	ModalMaxWidth = 92
)

// Mode selects the light or dark variant of the palette.
type Mode uint8

const (
	Dark Mode = iota
	Light
)

func (m Mode) String() string {
	if m == Light {
		return "light"
	}
	return "dark"
}

// Colors holds the semantic color tokens resolved for one mode and one color
// profile. Fg, Bg and BgElevated are always the terminal's own defaults: the
// TUI never paints an opaque background behind ordinary text.
type Colors struct {
	Fg          color.Color // fg: body text (terminal default)
	FgMuted     color.Color // fg.muted: labels, metadata, descriptions
	FgSubtle    color.Color // fg.subtle: separators, placeholders, disabled
	Bg          color.Color // bg: terminal default, never painted
	BgElevated  color.Color // bg.elevated: modals; terminal default, never painted
	Border      color.Color // border: resting panel border
	BorderFocus color.Color // border.focus: focused panel and modal border
	Accent      color.Color // accent: the single accent color
	Success     color.Color
	Warning     color.Color
	Error       color.Color
	Info        color.Color
	Selection   color.Color // selection: background of the selected row or text
	OnSelection color.Color // text drawn on Selection, Warning or Error fills
}

// token is one semantic color in its three fidelity levels.
type token struct {
	ansi      color.Color // 16 colors
	ansi256   string      // xterm 256-color index
	truecolor string      // 24-bit hex
}

type palette struct {
	fgMuted, fgSubtle, border              token
	accent, success, warning, danger, info token
	selection, onSelection                 token
}

var darkPalette = palette{
	fgMuted:     token{lipgloss.White, "249", "#A9B1C6"},
	fgSubtle:    token{lipgloss.BrightBlack, "245", "#8B93A7"},
	border:      token{lipgloss.BrightBlack, "242", "#6B7388"},
	accent:      token{lipgloss.BrightMagenta, "141", "#A78BFA"},
	success:     token{lipgloss.BrightGreen, "78", "#4ADE80"},
	warning:     token{lipgloss.BrightYellow, "214", "#FBBF24"},
	danger:      token{lipgloss.BrightRed, "204", "#FB7185"},
	info:        token{lipgloss.BrightBlue, "111", "#93C5FD"},
	selection:   token{lipgloss.BrightMagenta, "141", "#A78BFA"},
	onSelection: token{lipgloss.Black, "234", "#111827"},
}

var lightPalette = palette{
	fgMuted:     token{lipgloss.BrightBlack, "238", "#3F3F46"},
	fgSubtle:    token{lipgloss.BrightBlack, "242", "#646B79"},
	border:      token{lipgloss.White, "245", "#8B93A1"},
	accent:      token{lipgloss.Magenta, "55", "#6D28D9"},
	success:     token{lipgloss.Green, "22", "#166534"},
	warning:     token{lipgloss.Yellow, "94", "#92400E"},
	danger:      token{lipgloss.Red, "160", "#BE123C"},
	info:        token{lipgloss.Blue, "26", "#1D4ED8"},
	selection:   token{lipgloss.Magenta, "55", "#6D28D9"},
	onSelection: token{lipgloss.BrightWhite, "231", "#FFFFFF"},
}

func paletteFor(mode Mode) palette {
	if mode == Light {
		return lightPalette
	}
	return darkPalette
}

// resolveColors degrades the palette to the given profile:
// truecolor -> 256 -> 16 -> no color.
func resolveColors(mode Mode, profile colorprofile.Profile) Colors {
	p := paletteFor(mode)
	pick := func(t token) color.Color {
		switch profile {
		case colorprofile.TrueColor:
			return lipgloss.Color(t.truecolor)
		case colorprofile.ANSI256:
			return lipgloss.Color(t.ansi256)
		case colorprofile.ANSI:
			return t.ansi
		default:
			return lipgloss.NoColor{}
		}
	}
	return Colors{
		Fg:          lipgloss.NoColor{},
		FgMuted:     pick(p.fgMuted),
		FgSubtle:    pick(p.fgSubtle),
		Bg:          lipgloss.NoColor{},
		BgElevated:  lipgloss.NoColor{},
		Border:      pick(p.border),
		BorderFocus: pick(p.accent),
		Accent:      pick(p.accent),
		Success:     pick(p.success),
		Warning:     pick(p.warning),
		Error:       pick(p.danger),
		Info:        pick(p.info),
		Selection:   pick(p.selection),
		OnSelection: pick(p.onSelection),
	}
}
