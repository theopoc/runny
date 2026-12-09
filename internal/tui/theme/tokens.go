package theme

import (
	"fmt"
	"image/color"
	"strconv"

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
// profile. Fg and Bg are always the terminal's own defaults. The Surface*
// tokens are the only backgrounds the TUI paints, and only with 256 colors or
// more; see Theme.Painted.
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

	// Surfaces. All are NoColor when the theme is not painted.
	OnSurface     color.Color // surface.fg: default text on a painted surface
	Surface       color.Color // surface: bars and cards
	SurfaceWell   color.Color // surface.well: recessed cards and input rows
	SurfaceRaised color.Color // surface.raised: modals, keycaps, chips, active tab
	SurfaceHigh   color.Color // surface.high: resting buttons on a modal
	CursorRow     color.Color // cursor.row: background of the current row
	OnCursorRow   color.Color // text of the current row
	Track         color.Color // track: meters and the empty part of a progress bar
	Dim           color.Color // dim: text behind a modal
	TintSuccess   color.Color // pill backgrounds, one per tone
	TintWarning   color.Color
	TintError     color.Color
	TintInfo      color.Color
	TintAccent    color.Color
	TintNeutral   color.Color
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

	// base is the nominal screen background the surfaces were designed on.
	// It is never painted; dimming blends toward it.
	base string
	// tint is how much of a tone goes into its pill background.
	tint                                   float64
	onSurface, surface, well, raised, high token
	cursorRow, onCursorRow, track, dim     token
}

var darkPalette = palette{
	fgMuted:     token{lipgloss.White, "250", "#A2A7C4"},
	fgSubtle:    token{lipgloss.BrightBlack, "246", "#8C92B4"},
	border:      token{lipgloss.BrightBlack, "242", "#6B7388"},
	accent:      token{lipgloss.BrightMagenta, "147", "#B4A0FF"},
	success:     token{lipgloss.BrightGreen, "85", "#6EE7A0"},
	warning:     token{lipgloss.BrightYellow, "221", "#F9C96A"},
	danger:      token{lipgloss.BrightRed, "211", "#FF8FA3"},
	info:        token{lipgloss.BrightBlue, "117", "#8CC8FF"},
	selection:   token{lipgloss.BrightMagenta, "147", "#B4A0FF"},
	onSelection: token{lipgloss.Black, "234", "#171821"},

	base:        "#171821",
	tint:        0.18,
	onSurface:   token{nil, "253", "#DCDFF2"},
	surface:     token{nil, "235", "#1F2130"},
	well:        token{nil, "233", "#111219"},
	raised:      token{nil, "237", "#2D3047"},
	high:        token{nil, "239", "#3D4160"},
	cursorRow:   token{nil, "54", "#433F62"},
	onCursorRow: token{nil, "231", "#FFFFFF"},
	track:       token{nil, "240", "#4A4F70"},
	dim:         token{nil, "240", "#555A75"},
}

var lightPalette = palette{
	fgMuted:     token{lipgloss.BrightBlack, "238", "#3F3F46"},
	fgSubtle:    token{lipgloss.BrightBlack, "242", "#646B79"},
	border:      token{lipgloss.White, "245", "#8B93A1"},
	accent:      token{lipgloss.Magenta, "55", "#6D28D9"},
	success:     token{lipgloss.Green, "22", "#166534"},
	warning:     token{lipgloss.Yellow, "58", "#92400E"},
	danger:      token{lipgloss.Red, "124", "#BE123C"},
	info:        token{lipgloss.Blue, "25", "#1D4ED8"},
	selection:   token{lipgloss.Magenta, "55", "#6D28D9"},
	onSelection: token{lipgloss.BrightWhite, "231", "#FFFFFF"},

	base:        "#FFFFFF",
	tint:        0.12,
	onSurface:   token{nil, "235", "#1D2033"},
	surface:     token{nil, "255", "#EEF0F7"},
	well:        token{nil, "231", "#F7F8FC"},
	raised:      token{nil, "253", "#DDE1F0"},
	high:        token{nil, "251", "#C8CDE3"},
	cursorRow:   token{nil, "189", "#E2DCF6"},
	onCursorRow: token{nil, "16", "#14162A"},
	track:       token{nil, "250", "#B9BED6"},
	dim:         token{nil, "248", "#A9AEC2"},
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
	// Surfaces need colors the terminal does not redefine: 256 or more.
	surface := func(t token) color.Color {
		switch profile {
		case colorprofile.TrueColor:
			return lipgloss.Color(t.truecolor)
		case colorprofile.ANSI256:
			return lipgloss.Color(t.ansi256)
		default:
			return lipgloss.NoColor{}
		}
	}
	// A pill is tinted with its tone in truecolor and sits on the raised
	// surface with 256 colors.
	tint := func(t token) color.Color {
		if profile == colorprofile.TrueColor {
			return lipgloss.Color(blend(t.truecolor, p.surface.truecolor, p.tint))
		}
		return surface(p.raised)
	}
	return Colors{
		OnSurface:     surface(p.onSurface),
		Surface:       surface(p.surface),
		SurfaceWell:   surface(p.well),
		SurfaceRaised: surface(p.raised),
		SurfaceHigh:   surface(p.high),
		CursorRow:     surface(p.cursorRow),
		OnCursorRow:   surface(p.onCursorRow),
		Track:         surface(p.track),
		Dim:           surface(p.dim),
		TintSuccess:   tint(p.success),
		TintWarning:   tint(p.warning),
		TintError:     tint(p.danger),
		TintInfo:      tint(p.info),
		TintAccent:    tint(p.accent),
		TintNeutral:   tint(p.fgSubtle),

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

// blend mixes two "#RRGGBB" colors: alpha of a over b.
func blend(a, b string, alpha float64) string {
	ar, ag, ab := hexRGB(a)
	br, bg, bb := hexRGB(b)
	mix := func(x, y int) int { return int(float64(x)*alpha + float64(y)*(1-alpha) + 0.5) }
	return fmt.Sprintf("#%02X%02X%02X", mix(ar, br), mix(ag, bg), mix(ab, bb))
}

func hexRGB(hex string) (r, g, b int) {
	if len(hex) != 7 || hex[0] != '#' {
		return 0, 0, 0
	}
	value, err := strconv.ParseUint(hex[1:], 16, 32)
	if err != nil {
		return 0, 0, 0
	}
	return int(value >> 16), int(value >> 8 & 0xFF), int(value & 0xFF)
}
