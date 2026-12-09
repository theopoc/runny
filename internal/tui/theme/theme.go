// Package theme is runny's TUI design system: semantic color tokens, the
// spacing scale, the symbol set, typography roles and every reusable
// component. Rendering code outside this package must not build lipgloss
// styles, colors, borders or status glyphs of its own.
//
// See DESIGN_SYSTEM.md at the repository root.
package theme

import (
	"io"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// Options selects the variant of the design system to build.
type Options struct {
	Mode    Mode
	Profile colorprofile.Profile
	// ASCII replaces every non-ASCII glyph with its fallback.
	ASCII bool
}

// Theme is an immutable, fully resolved design system. Build one with New and
// share the pointer; rebuild it when the terminal background or color profile
// changes.
type Theme struct {
	Mode    Mode
	Profile colorprofile.Profile
	Unicode bool

	Color Colors
	Sym   Symbols
	Text  TextStyles

	// fills holds the opening escape sequence of each painted surface; all
	// are empty when the theme is not painted.
	fills [surfaceCount]string
	// lifts replaces, per surface, the foregrounds too faint to read on it.
	lifts   [surfaceCount]*strings.Replacer
	dimOpen string
	pills   map[Tone]lipgloss.Style
}

// TextStyles are the typography roles. Attribute usage is fixed:
//
//   - bold: titles, shortcut keys, the focused label, live or final statuses
//   - faint: disabled content only
//   - italic: placeholders and empty-state hints
//   - underline: the active tab and, without color, search matches
//   - reverse: the text cursor cell and, without 256 colors, selections
//
// Backgrounds are never set on ordinary text: surfaces are painted by the
// components (see Surface), and only capsules (pills, chips, keycaps,
// buttons) and selections carry a background of their own.
//
// On a dumb terminal or a pipe no attribute is emitted at all.
type TextStyles struct {
	Body        lipgloss.Style // fg
	Strong      lipgloss.Style // fg + bold
	Muted       lipgloss.Style // fg.muted
	Subtle      lipgloss.Style // fg.subtle
	Disabled    lipgloss.Style // fg.subtle + faint
	Placeholder lipgloss.Style // fg.subtle + italic
	Title       lipgloss.Style // accent + bold: focused titles, section headings
	TitleRest   lipgloss.Style // fg.muted + bold: resting titles, table headers
	Accent      lipgloss.Style // accent
	Key         lipgloss.Style // accent + bold: shortcut keys
	Success     lipgloss.Style
	Warning     lipgloss.Style
	Error       lipgloss.Style
	Info        lipgloss.Style
	Border      lipgloss.Style // border
	BorderFocus lipgloss.Style // border.focus
	BorderError lipgloss.Style // error
	Selection   lipgloss.Style // selected row or text
	Danger      lipgloss.Style // selected destructive action
	Match       lipgloss.Style // search match
	Cursor      lipgloss.Style // text cursor cell
	TabActive   lipgloss.Style
	Track       lipgloss.Style // meters and empty progress
	Chip        lipgloss.Style // neutral capsule
	Keycap      lipgloss.Style // shortcut key capsule, active tab label
	TabKey      lipgloss.Style // shortcut of the active header tab
	AppBadge    lipgloss.Style // the app name in the header
	ButtonRest  lipgloss.Style // resting button on a modal
}

// New resolves a theme for the given options.
func New(opts Options) *Theme {
	profile := opts.Profile
	if profile == colorprofile.Unknown {
		profile = colorprofile.TrueColor
	}
	th := &Theme{
		Mode:    opts.Mode,
		Profile: profile,
		Unicode: !opts.ASCII,
		Color:   resolveColors(opts.Mode, profile),
		Sym:     symbolsFor(!opts.ASCII),
	}
	th.Text = th.textStyles()
	th.buildSurfaces()
	return th
}

// Default is the dark, truecolor, Unicode theme. It ignores the environment,
// which makes it the right theme for tests.
func Default() *Theme {
	return New(Options{Mode: Dark, Profile: colorprofile.TrueColor})
}

// HasColor reports whether the profile can draw any color.
func (th *Theme) HasColor() bool {
	return th.Profile >= colorprofile.ANSI
}

// hasFills reports whether selection fills are drawn as colored backgrounds.
// With 16 colors or fewer the palette is terminal-defined, so selections fall
// back to reverse video, which is always legible.
func (th *Theme) hasFills() bool {
	return th.Profile >= colorprofile.ANSI256
}

// plain reports whether the output cannot render any SGR attribute: it is not
// a terminal, or it is a dumb one. Every style is then a no-op and components
// fall back to glyph markers.
func (th *Theme) plain() bool {
	return th.Profile <= colorprofile.NoTTY
}

func (th *Theme) textStyles() TextStyles {
	c := th.Color
	base := lipgloss.NewStyle()
	if th.plain() {
		return TextStyles{}
	}
	styles := TextStyles{
		Body:        base,
		Strong:      base.Bold(true),
		Muted:       base.Foreground(c.FgMuted),
		Subtle:      base.Foreground(c.FgSubtle),
		Disabled:    base.Foreground(c.FgSubtle),
		Placeholder: base.Foreground(c.FgSubtle).Italic(true),
		Title:       base.Foreground(c.Accent).Bold(true),
		TitleRest:   base.Foreground(c.FgMuted).Bold(true),
		Accent:      base.Foreground(c.Accent),
		Key:         base.Foreground(c.Accent).Bold(true),
		Success:     base.Foreground(c.Success),
		Warning:     base.Foreground(c.Warning),
		Error:       base.Foreground(c.Error),
		Info:        base.Foreground(c.Info),
		Border:      base.Foreground(c.Border),
		BorderFocus: base.Foreground(c.BorderFocus),
		BorderError: base.Foreground(c.Error),
		Cursor:      base.Reverse(true),
		TabActive:   base.Foreground(c.Accent).Bold(true).Underline(true).UnderlineSpaces(true),
	}
	styles.Track = styles.Subtle
	styles.Chip, styles.Keycap, styles.TabKey = styles.Muted, styles.Key, styles.Key
	styles.AppBadge, styles.ButtonRest = styles.Title, styles.Muted
	th.pills = nil
	if th.Painted() {
		styles.Track = base.Foreground(c.Track)
		styles.Chip = base.Foreground(c.FgMuted).Background(c.SurfaceRaised)
		styles.Keycap = base.Foreground(c.OnSurface).Background(c.SurfaceRaised).Bold(true)
		styles.TabKey = base.Foreground(c.Accent).Background(c.SurfaceRaised).Bold(true)
		styles.AppBadge = base.Foreground(c.OnSelection).Background(c.Accent).Bold(true)
		styles.ButtonRest = base.Foreground(c.FgMuted).Background(c.SurfaceHigh)
		th.pills = map[Tone]lipgloss.Style{
			ToneNeutral: base.Foreground(c.FgMuted).Background(c.TintNeutral),
			ToneMuted:   base.Foreground(c.FgMuted).Background(c.TintNeutral),
			ToneSubtle:  base.Foreground(c.FgMuted).Background(c.TintNeutral),
			ToneAccent:  base.Foreground(c.Accent).Background(c.TintAccent),
			ToneSuccess: base.Foreground(c.Success).Background(c.TintSuccess),
			ToneWarning: base.Foreground(c.Warning).Background(c.TintWarning),
			ToneError:   base.Foreground(c.Error).Background(c.TintError),
			ToneInfo:    base.Foreground(c.Info).Background(c.TintInfo),
		}
	}
	if th.hasFills() {
		styles.Selection = base.Foreground(c.OnSelection).Background(c.Selection).Bold(true)
		styles.Danger = base.Foreground(c.OnSelection).Background(c.Error).Bold(true)
		styles.Match = base.Foreground(c.OnSelection).Background(c.Warning).Bold(true)
	} else {
		styles.Selection = base.Reverse(true).Bold(true)
		styles.Danger = base.Foreground(c.Error).Reverse(true).Bold(true)
		styles.Match = base.Foreground(c.Warning).Bold(true).Underline(true).UnderlineSpaces(true)
	}
	if !th.HasColor() {
		// Without color, hierarchy relies on attributes alone.
		styles.Subtle = base.Faint(true)
		styles.Disabled = base.Faint(true)
		styles.Placeholder = base.Faint(true).Italic(true)
	}
	return styles
}

// Tone is a semantic color role for statuses, badges and notifications.
type Tone uint8

const (
	ToneNeutral Tone = iota
	ToneMuted
	ToneSubtle
	ToneAccent
	ToneSuccess
	ToneWarning
	ToneError
	ToneInfo
)

// Tone returns the text style of a tone. Strong tones are bold.
func (th *Theme) Tone(tone Tone, strong bool) lipgloss.Style {
	var style lipgloss.Style
	switch tone {
	case ToneMuted:
		style = th.Text.Muted
	case ToneSubtle:
		style = th.Text.Subtle
	case ToneAccent:
		style = th.Text.Accent
	case ToneSuccess:
		style = th.Text.Success
	case ToneWarning:
		style = th.Text.Warning
	case ToneError:
		style = th.Text.Error
	case ToneInfo:
		style = th.Text.Info
	default:
		style = th.Text.Body
	}
	if strong && !th.plain() {
		style = style.Bold(true)
	}
	return style
}

// ParseMode converts a "--theme" value. The second result is false for
// "auto" (or empty), meaning the caller should detect the background.
func ParseMode(value string) (mode Mode, forced bool, ok bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "auto":
		return Dark, false, true
	case "dark":
		return Dark, true, true
	case "light":
		return Light, true, true
	default:
		return Dark, false, false
	}
}

// DetectProfile returns the color profile for an output and environment. It
// follows colorprofile's detection and additionally honors any non-empty
// NO_COLOR value, as https://no-color.org specifies.
func DetectProfile(output io.Writer, environ []string) colorprofile.Profile {
	profile := colorprofile.Detect(output, environ)
	if lookupEnv(environ, "NO_COLOR") != "" && profile > colorprofile.ASCII {
		return colorprofile.ASCII
	}
	return profile
}

// DetectASCII reports whether the environment cannot display Unicode glyphs:
// RUNNY_ASCII is set, the terminal is "dumb" or the Linux console, or the
// locale is explicitly not UTF-8.
func DetectASCII(environ []string) bool {
	if value := lookupEnv(environ, "RUNNY_ASCII"); value != "" && value != "0" && !strings.EqualFold(value, "false") {
		return true
	}
	switch lookupEnv(environ, "TERM") {
	case "dumb", "linux":
		return true
	}
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		value := strings.ToLower(lookupEnv(environ, name))
		if value == "" {
			continue
		}
		return !strings.Contains(value, "utf-8") && !strings.Contains(value, "utf8")
	}
	return false
}

func lookupEnv(environ []string, name string) string {
	prefix := name + "="
	value := ""
	for _, entry := range environ {
		if strings.HasPrefix(entry, prefix) {
			value = strings.TrimPrefix(entry, prefix)
		}
	}
	return value
}
