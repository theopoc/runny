package theme

import (
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// Surface is a painted background. The TUI is built from a few flat surfaces
// instead of borders: bars and cards, recessed wells, and raised elements.
//
// Surfaces are only painted when the terminal has 256 colors or more. With 16
// colors or fewer, and under NO_COLOR, every surface is transparent and the
// components fall back to borders, brackets and reverse video.
type Surface uint8

const (
	SurfaceNone   Surface = iota // the terminal's own background
	SurfaceCard                  // bars and cards
	SurfaceWell                  // recessed: output, details, input rows
	SurfaceRaised                // modals, keycaps, chips, the active tab
	SurfaceHigh                  // resting buttons on a modal
	surfaceCursor                // the current row of a list
	surfaceCount
)

// Painted reports whether surfaces are drawn as colored backgrounds.
func (th *Theme) Painted() bool {
	return th.Profile >= colorprofile.ANSI256
}

// sgrOpen returns the escape sequence a style emits before its text, and the
// one it emits after.
func sgrOpen(style lipgloss.Style) (open, reset string) {
	const marker = "\x00"
	rendered := style.Render(marker)
	index := strings.Index(rendered, marker)
	if index < 0 {
		return "", ""
	}
	return rendered[:index], rendered[index+len(marker):]
}

func (th *Theme) buildSurfaces() {
	if !th.Painted() {
		return
	}
	c := th.Color
	base := lipgloss.NewStyle().Foreground(c.OnSurface)
	styles := [surfaceCount]lipgloss.Style{
		SurfaceCard:   base.Background(c.Surface),
		SurfaceWell:   base.Background(c.SurfaceWell),
		SurfaceRaised: base.Background(c.SurfaceRaised),
		SurfaceHigh:   base.Background(c.SurfaceHigh),
		surfaceCursor: lipgloss.NewStyle().Foreground(c.OnCursorRow).Background(c.CursorRow).Bold(true),
	}
	for surface := SurfaceCard; surface < surfaceCount; surface++ {
		th.fills[surface], _ = sgrOpen(styles[surface])
	}
	th.dimOpen, _ = sgrOpen(lipgloss.NewStyle().Foreground(c.Dim))

	// Faint text would be unreadable on the lighter surfaces: there it takes
	// the next stronger color.
	foreground := func(color color.Color) string {
		open, _ := sgrOpen(lipgloss.NewStyle().Foreground(color))
		return strings.TrimSuffix(strings.TrimPrefix(open, "\x1b["), "m")
	}
	subtle, muted := foreground(c.FgSubtle), foreground(c.FgMuted)
	th.lifts[SurfaceRaised] = strings.NewReplacer(subtle, muted)
	th.lifts[SurfaceHigh] = th.lifts[SurfaceRaised]
	th.lifts[surfaceCursor] = strings.NewReplacer(subtle, foreground(c.OnCursorRow), muted, foreground(c.OnCursorRow))
}

// On paints a rendered line with a surface, at exactly width cells. The
// surface shows through every part of the line that has no background of its
// own. Without painted surfaces the line is only fitted to width.
func (th *Theme) On(surface Surface, line string, width int) string {
	return th.paint(th.Fit(line, width), surface)
}

// paint fills line with a surface. The surface's own colors are restored
// after every reset inside the line, so nested styles never punch a hole.
func (th *Theme) paint(line string, surface Surface) string {
	open := th.fills[surface]
	if open == "" {
		return line
	}
	lift := th.lifts[surface]
	body := rewriteSGR(line, func(sequence, params string) string {
		if lift != nil {
			sequence = "\x1b[" + lift.Replace(params) + "m"
		}
		if sgrResets(params) {
			return sequence + open
		}
		return sequence
	})
	return open + body + sgrReset
}

// sgrReset is the sequence that clears every attribute.
const sgrReset = "\x1b[m"

// rewriteSGR replaces every SGR sequence of line with fn's result. fn gets
// the whole sequence and its parameter string.
func rewriteSGR(line string, fn func(sequence, params string) string) string {
	if !strings.Contains(line, "\x1b[") {
		return line
	}
	var b strings.Builder
	b.Grow(len(line) + 32)
	for {
		start := strings.Index(line, "\x1b[")
		if start < 0 {
			b.WriteString(line)
			return b.String()
		}
		b.WriteString(line[:start])
		end := start + 2
		for end < len(line) && (line[end] < 0x40 || line[end] > 0x7E) {
			end++
		}
		if end >= len(line) {
			b.WriteString(line[start:])
			return b.String()
		}
		sequence := line[start : end+1]
		if line[end] == 'm' {
			b.WriteString(fn(sequence, line[start+2:end]))
		} else {
			b.WriteString(sequence)
		}
		line = line[end+1:]
	}
}

// sgrParams walks SGR parameters, reporting extended colors (38 and 48) as
// one parameter with its arguments.
func sgrParams(params string, fn func(code string, args []string)) {
	parts := strings.Split(params, ";")
	for i := 0; i < len(parts); i++ {
		code := parts[i]
		if (code == "38" || code == "48") && i+1 < len(parts) {
			size := 0
			switch parts[i+1] {
			case "2":
				size = 4
			case "5":
				size = 2
			}
			if size > 0 && i+size < len(parts) {
				fn(code, parts[i+1:i+1+size])
				i += size
				continue
			}
		}
		fn(code, nil)
	}
}

// sgrResets reports whether an SGR sequence clears the foreground or the
// background.
func sgrResets(params string) bool {
	resets := false
	sgrParams(params, func(code string, _ []string) {
		switch code {
		case "", "0", "39", "49":
			resets = true
		}
	})
	return resets
}

// dimBackgroundShare is how much of a surface's color stays visible behind a
// modal; the rest blends into the screen background.
const dimBackgroundShare = 0.5

// dimPainted fades a painted line: text loses its color and attributes, and
// surfaces sink toward the screen background.
func (th *Theme) dimPainted(line string) string {
	baseR, baseG, baseB := hexRGB(paletteFor(th.Mode).base)
	sink := func(value string, base int) string {
		n, err := strconv.Atoi(value)
		if err != nil {
			return value
		}
		return strconv.Itoa(int(float64(n)*dimBackgroundShare + float64(base)*(1-dimBackgroundShare) + 0.5))
	}
	// The background in effect carries over sequences that only change the
	// foreground.
	background := ""
	body := rewriteSGR(line, func(_ string, params string) string {
		sgrParams(params, func(code string, args []string) {
			switch {
			case code == "48" && len(args) == 4:
				background = "\x1b[48;2;" + sink(args[1], baseR) + ";" + sink(args[2], baseG) + ";" + sink(args[3], baseB) + "m"
			case code == "48" && len(args) == 2:
				background = "\x1b[48;5;" + args[1] + "m"
			case code == "", code == "0", code == "49":
				background = ""
			}
		})
		return sgrReset + background + th.dimOpen
	})
	return th.dimOpen + body + sgrReset
}

// ---------------------------------------------------------------- Pills ---

// Pill renders a short status as a tinted capsule: " text " in the tone's
// color on the tone's tint. Without painted surfaces it is colored text.
func (th *Theme) Pill(tone Tone, text string) string {
	if !th.Painted() {
		return th.Tone(tone, true).Render(text)
	}
	return th.pills[tone].Render(Gap(Space1) + text + Gap(Space1))
}

// Capsules joins pills or chips on one line: a space apart when surfaces are
// painted, separated by the separator symbol otherwise, where nothing else
// tells them apart.
func (th *Theme) Capsules(parts ...string) string {
	if th.Painted() {
		return strings.Join(parts, Gap(Space1))
	}
	return strings.Join(parts, th.Text.Subtle.Render(th.Sym.Sep()))
}

// PillWidth is the number of cells Pill adds around its text.
func (th *Theme) PillWidth() int {
	if th.Painted() {
		return 2 * Space1
	}
	return 0
}

// Chip renders a neutral value, such as a setting shown beside the command,
// as a capsule on the raised surface. Without painted surfaces it is muted
// text.
func (th *Theme) Chip(text string) string {
	if !th.Painted() {
		return th.Text.Muted.Render(text)
	}
	return th.Text.Chip.Render(Gap(Space1) + text + Gap(Space1))
}

// Keycap renders a shortcut key: a raised cap when surfaces are painted,
// "[key]" otherwise. Both forms take the same number of cells.
func (th *Theme) Keycap(key string) string {
	if !th.Painted() {
		return th.Text.Key.Render(KeyToken(key))
	}
	return th.Text.Keycap.Render(Gap(Space1) + key + Gap(Space1))
}

// ---------------------------------------------------------------- Header ---

// HeaderTab is one top-level view in the header.
type HeaderTab struct {
	Key   string
	Label string
}

// Header is the first line of every screen: the app badge, the top-level
// views with the active one raised, and context flush to the right.
type Header struct {
	App    string
	Tabs   []HeaderTab
	Active int
	Right  string // rendered context, dropped when it does not fit
	Width  int
}

// Header renders the header bar.
func (th *Theme) Header(h Header) string {
	var left strings.Builder
	gap := Gap(Space1)
	if h.Width >= BreakCompact {
		gap = Gap(Space2)
	}
	if th.Painted() {
		left.WriteString(th.Text.AppBadge.Render(Gap(Space1) + h.App + Gap(Space1)))
	} else {
		left.WriteString(Gap(Space1) + th.Text.Title.Render(h.App))
	}
	left.WriteString(gap)
	for i, tab := range h.Tabs {
		if i > 0 && h.Width >= BreakCompact {
			left.WriteString(Gap(Space1))
		}
		left.WriteString(th.headerTab(tab, i == h.Active))
	}
	line := left.String()
	if h.Right != "" && Width(line)+Space2+Width(h.Right)+Space1 <= h.Width {
		line = th.Between(line, h.Right+Gap(Space1), h.Width)
	}
	return th.On(SurfaceCard, line, h.Width)
}

func (th *Theme) headerTab(tab HeaderTab, active bool) string {
	key := Gap(Space1) + tab.Key + Gap(Space1)
	label := tab.Label + Gap(Space1)
	switch {
	case active && th.Painted():
		return th.Text.TabKey.Render(key) + th.Text.Keycap.Render(label)
	case active && th.plain():
		return " [" + tab.Key + " " + tab.Label + "]"
	case active:
		return Gap(Space1) + th.Text.TabActive.Render(tab.Key+" "+tab.Label) + Gap(Space1)
	default:
		return th.Text.Subtle.Render(key) + th.Text.Muted.Render(label)
	}
}

// ------------------------------------------------------------- Segments ---

// Segment is one part of a segmented bar.
type Segment struct {
	Tone  Tone
	Count int
}

// Segments renders counts as a thin bar of width cells, one colored run per
// segment, proportional to its count. With nothing to count the bar is an
// empty track.
func (th *Theme) Segments(segments []Segment, width int) string {
	width = max(1, width)
	total := 0
	for _, segment := range segments {
		total += max(0, segment.Count)
	}
	if total == 0 {
		return th.Text.Track.Render(strings.Repeat(th.Sym.BarFull, width))
	}
	var b strings.Builder
	used, seen := 0, 0
	for _, segment := range segments {
		if segment.Count <= 0 {
			continue
		}
		seen += segment.Count
		// Rounding the running total keeps the bar exactly width cells.
		end := seen * width / total
		cells := end - used
		if cells <= 0 {
			continue
		}
		used = end
		style := th.Tone(segment.Tone, false)
		if segment.Tone == ToneSubtle || segment.Tone == ToneMuted || segment.Tone == ToneNeutral {
			style = th.Text.Track
		}
		b.WriteString(style.Render(strings.Repeat(th.Sym.BarFull, cells)))
	}
	if used < width {
		b.WriteString(th.Text.Track.Render(strings.Repeat(th.Sym.BarFull, width-used)))
	}
	return b.String()
}

// MeterWidth is the width of the duration meter of a list row.
const MeterWidth = 6

// Meter renders value against the longest value as a bar of at most
// MeterWidth cells, padded to MeterWidth. Any positive value shows at least
// one cell.
func (th *Theme) Meter(value, longest float64, current bool) string {
	cells := 0
	if value > 0 && longest > 0 {
		cells = min(MeterWidth, max(1, int(value/longest*MeterWidth+0.5)))
	}
	style := th.Text.Track
	if current {
		style = th.Text.Accent
	}
	return style.Render(strings.Repeat(th.Sym.Meter, cells)) + Gap(MeterWidth-cells)
}

// ------------------------------------------------------------- Input row ---

// InputRow renders a one-line input inside a card: a prompt and the value on
// a recessed row. Value is already rendered, usually with InputText.
func (th *Theme) InputRow(prompt, value string, width int, state State) string {
	style := th.Text.Key
	if state == StateError {
		style = th.Tone(ToneError, true)
	}
	return th.On(SurfaceWell, Gap(Space1)+style.Render(prompt)+Gap(Space1)+value, width)
}

// ---------------------------------------------------------------- Blocks ---

// CenterBlock centers lines in a width by height area.
func CenterBlock(lines []string, width, height int) []string {
	if len(lines) >= height {
		lines = lines[:max(0, height)]
	}
	top := (height - len(lines)) / 2
	block := make([]string, 0, height)
	for range top {
		block = append(block, "")
	}
	for _, line := range lines {
		block = append(block, Gap(max(0, (width-Width(line))/2))+line)
	}
	for len(block) < height {
		block = append(block, "")
	}
	return block
}

// OverlayAt places overlay on background with its top-left corner at column
// left of line top.
func OverlayAt(background, overlay []string, left, top int) []string {
	if len(background) == 0 || len(overlay) == 0 {
		return background
	}
	width := 0
	for _, row := range background {
		width = max(width, Width(row))
	}
	overlayWidth := 0
	for _, row := range overlay {
		overlayWidth = max(overlayWidth, Width(row))
	}
	left = max(0, min(left, width-overlayWidth))
	result := append([]string(nil), background...)
	for i, overlayRow := range overlay {
		row := top + i
		if row < 0 || row >= len(result) {
			continue
		}
		result[row] = splice(PadRight(result[row], width), PadRight(overlayRow, overlayWidth), left, overlayWidth, width)
	}
	return result
}
