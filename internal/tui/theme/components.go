package theme

import (
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// State is the interaction state shared by every component.
type State uint8

const (
	StateNormal   State = iota // resting
	StateFocus                 // owns keyboard input
	StateSelected              // current row or chosen value
	StateDisabled              // unavailable or behind a modal
	StateError                 // destructive or failed
)

// ---------------------------------------------------------------- Panel ---

// Panel is a titled card. On a painted theme it is a flat surface with its
// title on the first line; otherwise it is a bordered box with the title in
// the border. Both forms have the same chrome, so layouts never depend on the
// form. Rows are already rendered; each is truncated or padded to the content
// width.
type Panel struct {
	Title  string
	Meta   string // rendered; follows the title
	Aside  string // rendered; flush right on the title line
	Rows   []string
	Width  int   // outer width, minimum 5
	Height int   // outer height; 0 fits the rows
	State  State // Normal, Focus, Disabled or Error
	Well   bool  // recessed surface, for content rather than controls
}

// PanelChrome is the number of cells a panel adds around its content on each
// axis: two cells per side horizontally (border and padding, or padding
// alone), and the title line plus the closing line vertically.
const (
	PanelChromeWidth  = 2 * (1 + Space1)
	PanelChromeHeight = 2
)

// Panel renders a panel as lines of exactly Width cells.
func (th *Theme) Panel(p Panel) []string {
	width := max(p.Width, PanelChromeWidth+1)
	height := p.Height
	if height <= 0 {
		height = len(p.Rows) + PanelChromeHeight
	}
	height = max(height, PanelChromeHeight+1)
	if th.Painted() {
		return th.card(p, width, height)
	}
	border, titleStyle := th.panelStyles(p.State)
	sym := th.Sym

	lines := make([]string, 0, height)
	fill := width - 2
	// A title needs the corner, one rule cell and a space on each side.
	titleWidth := width - (2 + 1 + 2*Space1)
	if p.Title == "" || titleWidth < 1 {
		lines = append(lines, border.Render(sym.TopLeft+strings.Repeat(sym.Horizontal, fill)+sym.TopRight))
	} else {
		title := p.Title
		if p.State == StateFocus && !th.HasColor() {
			title = sym.Focus + " " + title
		}
		title = titleStyle.Render(th.Truncate(title, titleWidth))
		if p.Meta != "" && ansi.StringWidth(title)+Space2+ansi.StringWidth(p.Meta) <= titleWidth {
			title += Gap(Space2) + p.Meta
		}
		used := 1 + Space1 + ansi.StringWidth(title) + Space1
		aside := ""
		if p.Aside != "" && used+ansi.StringWidth(p.Aside)+2*Space1+2 <= fill {
			aside = Gap(Space1) + p.Aside + Gap(Space1) + border.Render(sym.Horizontal)
		}
		lines = append(lines,
			border.Render(sym.TopLeft+sym.Horizontal)+
				Gap(Space1)+title+Gap(Space1)+
				border.Render(strings.Repeat(sym.Horizontal, max(0, fill-used-ansi.StringWidth(aside))))+
				aside+border.Render(sym.TopRight))
	}
	contentWidth := width - PanelChromeWidth
	side := border.Render(sym.Vertical)
	for i := 0; i < height-PanelChromeHeight; i++ {
		row := ""
		if i < len(p.Rows) {
			row = p.Rows[i]
		}
		if p.State == StateDisabled {
			row = th.Text.Disabled.Render(ansi.Strip(row))
		}
		lines = append(lines, side+Gap(Space1)+th.Fit(row, contentWidth)+Gap(Space1)+side)
	}
	lines = append(lines, border.Render(sym.BottomLeft+strings.Repeat(sym.Horizontal, fill)+sym.BottomRight))
	return lines
}

// card renders a panel as a flat surface: the title line, the rows and one
// closing line. The current row of a list runs edge to edge, with the cursor
// bar on the card's first cell.
func (th *Theme) card(p Panel, width, height int) []string {
	surface := SurfaceCard
	if p.Well {
		surface = SurfaceWell
	}
	contentWidth := width - PanelChromeWidth
	pad := Gap(PanelChromeWidth / 2)
	lines := make([]string, 0, height)
	if p.Title == "" {
		lines = append(lines, th.On(surface, "", width))
	} else {
		title := th.cardTitleStyle(p.State).Render(th.Truncate(strings.ToUpper(p.Title), contentWidth))
		if p.Meta != "" && ansi.StringWidth(title)+Space2+ansi.StringWidth(p.Meta) <= contentWidth {
			title += Gap(Space2) + p.Meta
		}
		lines = append(lines, th.On(surface, pad+th.Between(title, p.Aside, contentWidth), width))
	}
	for i := 0; i < height-PanelChromeHeight; i++ {
		row := ""
		if i < len(p.Rows) {
			row = p.Rows[i]
		}
		if p.State == StateDisabled {
			row = th.Text.Disabled.Render(ansi.Strip(row))
		}
		lines = append(lines, th.On(surface, th.bleed(row, contentWidth), width))
	}
	return append(lines, th.On(surface, "", width))
}

// bleed pads a content row to the full width of its card. The current row of
// a list runs edge to edge, with the cursor bar on the card's first cell.
func (th *Theme) bleed(row string, contentWidth int) string {
	pad := Gap(PanelChromeWidth / 2)
	if open := th.fills[surfaceCursor]; open != "" && strings.HasPrefix(row, open) {
		return th.paint(th.Text.Accent.Render(th.Sym.CursorBar)+Gap(Space1), surfaceCursor) +
			th.Fit(row, contentWidth) + th.paint(pad, surfaceCursor)
	}
	return pad + th.Fit(row, contentWidth)
}

func (th *Theme) cardTitleStyle(state State) lipgloss.Style {
	switch state {
	case StateFocus, StateSelected:
		return th.Text.Title
	case StateError:
		return th.Tone(ToneError, true)
	case StateDisabled:
		return th.Text.Disabled
	default:
		return th.Text.Subtle.Bold(true)
	}
}

func (th *Theme) panelStyles(state State) (border, title lipgloss.Style) {
	switch state {
	case StateFocus, StateSelected:
		return th.Text.BorderFocus, th.Text.Title
	case StateError:
		return th.Text.BorderError, th.Tone(ToneError, true)
	case StateDisabled:
		return th.Text.Disabled, th.Text.Disabled
	default:
		return th.Text.Border, th.Text.TitleRest
	}
}

// ---------------------------------------------------------------- Modal ---

// Modal is a floating box: a raised surface on a painted theme, a focused
// bordered panel otherwise. Danger marks a destructive confirmation.
type Modal struct {
	Title  string
	Aside  string // rendered; flush right on the title line
	Rows   []string
	Width  int  // available width
	Outer  int  // exact outer width; overrides Width and Fit
	Height int  // outer height; 0 fits the rows
	Fit    bool // shrink to the widest row instead of the proportional width
	Danger bool
}

// ModalWidth returns the outer width of a proportional modal for an available
// width: 80% of it, clamped to [ModalMinWidth, ModalMaxWidth] and to the
// available width itself.
func ModalWidth(available int) int {
	width := min(available*80/100, ModalMaxWidth)
	if width < ModalMinWidth {
		width = min(available, ModalMinWidth)
	}
	return width
}

// Modal renders a modal as lines.
func (th *Theme) Modal(m Modal) []string {
	width := ModalWidth(m.Width)
	if m.Fit {
		width = ansi.StringWidth(m.Title) + ansi.StringWidth(m.Aside) + PanelChromeWidth + 2
		for _, row := range m.Rows {
			width = max(width, ansi.StringWidth(row)+PanelChromeWidth)
		}
		width = min(m.Width, width)
	}
	if m.Outer > 0 {
		width = m.Outer
	}
	state := StateFocus
	if m.Danger {
		state = StateError
	}
	if th.Painted() {
		return th.sheet(m, width)
	}
	return th.Panel(Panel{Title: m.Title, Aside: m.Aside, Rows: m.Rows, Width: width, Height: m.Height, State: state})
}

// ModalChromeHeight is the number of lines a modal adds around its rows.
func (th *Theme) ModalChromeHeight(titled bool) int {
	switch {
	case !th.Painted():
		return PanelChromeHeight
	case titled:
		return 4
	default:
		return 2
	}
}

// sheet renders a modal as a raised surface: a blank line, the title, a blank
// line, the rows and a closing blank line.
func (th *Theme) sheet(m Modal, width int) []string {
	width = max(width, PanelChromeWidth+1)
	contentWidth := width - PanelChromeWidth
	chrome := th.ModalChromeHeight(m.Title != "")
	rows := m.Rows
	if m.Height > 0 {
		rows = rows[:min(len(rows), max(0, m.Height-chrome))]
	}
	blank := th.On(SurfaceRaised, "", width)
	lines := []string{blank}
	if m.Title != "" {
		style := th.Text.Strong
		if m.Danger {
			style = th.Tone(ToneError, true)
		}
		title := Gap(PanelChromeWidth/2) + th.Between(style.Render(m.Title), m.Aside, contentWidth)
		lines = append(lines, th.On(SurfaceRaised, title, width), blank)
	}
	for _, row := range rows {
		lines = append(lines, th.On(SurfaceRaised, th.bleed(row, contentWidth), width))
	}
	for m.Height > 0 && len(lines) < m.Height-1 {
		lines = append(lines, blank)
	}
	return append(lines, blank)
}

// ClipRows keeps rows within height lines, replacing the last visible one
// with an overflow notice when some are hidden.
func (th *Theme) ClipRows(rows []string, height int) []string {
	height = max(1, height)
	if len(rows) <= height {
		return rows
	}
	clipped := append([]string(nil), rows[:height]...)
	clipped[height-1] = th.Text.Subtle.Render(th.Sym.Ellipsis + " more, resize terminal for full view")
	return clipped
}

// Dim re-renders a block in the disabled style, line by line. It is used for
// content that sits behind a modal.
func (th *Theme) Dim(block string) string {
	lines := strings.Split(block, "\n")
	for i, line := range lines {
		if th.Painted() {
			lines[i] = th.dimPainted(line)
		} else {
			lines[i] = th.Text.Disabled.Render(ansi.Strip(line))
		}
	}
	return strings.Join(lines, "\n")
}

// splice replaces overlayWidth cells of line, starting at column left, with
// overlay. Styles never leak across the three parts.
func splice(line, overlay string, left, overlayWidth, width int) string {
	// Plain text has no style to contain.
	reset := sgrReset
	if !strings.Contains(line, "\x1b") && !strings.Contains(overlay, "\x1b") {
		reset = ""
	}
	return ansi.Cut(line, 0, left) + reset + overlay + reset + ansi.Cut(line, left+overlayWidth, width)
}

// --------------------------------------------------------------- Layout ---

// Overlay centers overlay on top of background, which is width cells wide.
func Overlay(background, overlay string, width int) string {
	backgroundLines := strings.Split(background, "\n")
	overlayLines := strings.Split(overlay, "\n")
	overlayWidth := 0
	for _, line := range overlayLines {
		overlayWidth = max(overlayWidth, ansi.StringWidth(line))
	}
	if overlayWidth <= 0 {
		return background
	}
	left := max(0, (width-overlayWidth)/2)
	top := max(0, (len(backgroundLines)-len(overlayLines))/2)
	for i, overlayLine := range overlayLines {
		row := top + i
		if row >= len(backgroundLines) {
			break
		}
		backgroundLines[row] = splice(PadRight(backgroundLines[row], width), PadRight(overlayLine, overlayWidth), left, overlayWidth, width)
	}
	return strings.Join(backgroundLines, "\n")
}

// OverlayCorner places overlay in the bottom-right corner of background,
// offset by right and bottom cells.
func OverlayCorner(background, overlay []string, right, bottom int) []string {
	if len(background) == 0 || len(overlay) == 0 {
		return background
	}
	width := ansi.StringWidth(background[0])
	overlayWidth := 0
	for _, row := range overlay {
		overlayWidth = max(overlayWidth, ansi.StringWidth(row))
	}
	left := max(0, width-right-overlayWidth)
	top := max(0, len(background)-bottom-len(overlay))
	result := append([]string(nil), background...)
	for i, overlayRow := range overlay {
		row := top + i
		if row >= len(result) {
			break
		}
		result[row] = splice(PadRight(result[row], width), PadRight(overlayRow, overlayWidth), left, overlayWidth, width)
	}
	return result
}

// Columns joins two blocks of lines side by side with a Space2 gutter.
func Columns(left, right []string) string {
	var b strings.Builder
	height := max(len(left), len(right))
	leftWidth := 0
	if len(left) > 0 {
		leftWidth = ansi.StringWidth(left[0])
	}
	for i := range height {
		if i < len(left) {
			b.WriteString(left[i])
		} else {
			b.WriteString(Gap(leftWidth))
		}
		b.WriteString(Gap(Space2))
		if i < len(right) {
			b.WriteString(right[i])
		}
		if i < height-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// Rule returns a horizontal rule of width cells.
func (th *Theme) Rule(width int) string {
	return th.Text.Subtle.Render(strings.Repeat(th.Sym.Horizontal, max(0, width)))
}

// Divider returns the vertical divider between two columns inside a panel,
// padded with one space on each side.
func (th *Theme) Divider() string {
	return th.Text.Border.Render(Gap(Space1) + th.Sym.Vertical + Gap(Space1))
}

// DividerWidth is the cell width of Divider.
const DividerWidth = Space1 + 1 + Space1

// ----------------------------------------------------- Header / statusbar ---

// Bar renders a one-line header or status bar: a Space1 margin, left content
// truncated to fit, and right content flush to the edge.
func (th *Theme) Bar(left, right string, width int) string {
	return th.Between(Gap(Space1)+left, right, width)
}

// Message renders an inline notification: a tone symbol followed by text.
func (th *Theme) Message(tone Tone, text string) string {
	symbol := th.Sym.Bullet
	switch tone {
	case ToneSuccess:
		symbol = th.Sym.Success
	case ToneWarning:
		symbol = th.Sym.Warning
	case ToneError:
		symbol = th.Sym.Failure
	}
	return th.Tone(tone, tone == ToneError).Render(symbol + " " + text)
}

// ErrorMessage renders an error notification.
func (th *Theme) ErrorMessage(text string) string {
	return th.Message(ToneError, text)
}

// Badge renders a status as a colored symbol and label.
func (th *Theme) Badge(tone Tone, strong bool, symbol, label string) string {
	text := symbol
	if label != "" {
		text += " " + label
	}
	return th.Tone(tone, strong).Render(text)
}

// ----------------------------------------------------------------- List ---

// Gutter is the width of the cursor gutter of a list row. A painted theme
// marks the current row with its fill, so it needs no gutter.
func (th *Theme) Gutter() int {
	if th.Painted() {
		return Space0
	}
	return Space2
}

// CursorPrefix returns the gutter of a list row, Gutter cells wide.
func (th *Theme) CursorPrefix(current bool) string {
	if th.Painted() {
		return ""
	}
	if current {
		return th.Sym.Cursor + Gap(Space1)
	}
	return Gap(Space2)
}

// ListRow renders one row of a list at exactly width cells. StateSelected
// fills the row with the selection style, for the current row of a
// selectable list or table. StateFocus marks the current control of a form in
// the accent color without a fill. StateDisabled dims the row.
func (th *Theme) ListRow(text string, width int, state State) string {
	switch state {
	case StateSelected:
		if th.Painted() {
			// The current row keeps the colors of its cells.
			return th.paint(th.Fit(text, width), surfaceCursor)
		}
		return th.fill(th.Fit(text, width))
	case StateFocus:
		return th.Text.Title.Render(th.Fit(ansi.Strip(text), width))
	case StateDisabled:
		return th.Text.Disabled.Render(th.Fit(ansi.Strip(text), width))
	case StateError:
		return th.Text.Error.Render(th.Fit(ansi.Strip(text), width))
	default:
		return th.Fit(text, width)
	}
}

// SplitRow renders the current row of a list whose right part keeps its own
// colors: left is fitted to leftWidth and marked as current, right follows.
func (th *Theme) SplitRow(left string, leftWidth int, right string) string {
	if th.Painted() {
		return th.paint(th.Fit(left, leftWidth)+right, surfaceCursor)
	}
	return th.fill(th.Fit(left, leftWidth)) + right
}

// fill renders text with the selection style. Every other style is dropped so
// the row reads as one block, except match highlights, which stay visible.
func (th *Theme) fill(text string) string {
	const marker = "\x00"
	bounds := strings.SplitN(th.Text.Match.Render(marker), marker, 2)
	open, reset := bounds[0], bounds[len(bounds)-1]
	if open == "" || !strings.Contains(text, open) {
		return th.Text.Selection.Render(ansi.Strip(text))
	}
	var b strings.Builder
	for text != "" {
		start := strings.Index(text, open)
		if start < 0 {
			b.WriteString(th.Text.Selection.Render(ansi.Strip(text)))
			break
		}
		if plain := ansi.Strip(text[:start]); plain != "" {
			b.WriteString(th.Text.Selection.Render(plain))
		}
		text = text[start+len(open):]
		end := strings.Index(text, reset)
		if end < 0 {
			end = len(text)
		}
		b.WriteString(th.Text.Match.Render(text[:end]))
		text = text[min(len(text), end+len(reset)):]
	}
	return b.String()
}

// ---------------------------------------------------------------- Table ---

// Column describes one table column. A Width of 0 makes the column flexible;
// a table has at most one flexible column.
type Column struct {
	Title string
	Width int
	Right bool // right-align
}

// Table is a header plus rows of cells, with an optional current row.
type Table struct {
	Columns []Column
	Rows    [][]string
	Cursor  int // index of the current row; -1 for none
	Width   int
}

// TableHeader renders the header line of a table.
func (th *Theme) TableHeader(columns []Column, width int) string {
	cells := make([]string, len(columns))
	for i, column := range columns {
		cells[i] = column.Title
	}
	return th.Text.TitleRest.Render(th.Truncate(Gap(th.Gutter())+th.tableLine(columns, cells, width), width))
}

// TableRow renders one table row at exactly width cells.
func (th *Theme) TableRow(columns []Column, cells []string, width int, state State) string {
	line := th.CursorPrefix(state == StateSelected) + th.tableLine(columns, cells, width)
	return th.ListRow(line, width, state)
}

// Table renders the header and every row.
func (th *Theme) Table(t Table) []string {
	lines := []string{th.TableHeader(t.Columns, t.Width)}
	for i, cells := range t.Rows {
		state := StateNormal
		if i == t.Cursor {
			state = StateSelected
		}
		lines = append(lines, th.TableRow(t.Columns, cells, t.Width, state))
	}
	return lines
}

func (th *Theme) tableLine(columns []Column, cells []string, width int) string {
	fixed := th.Gutter()
	for i, column := range columns {
		fixed += column.Width
		if i > 0 {
			fixed += Space2
		}
	}
	flex := max(1, width-fixed)
	parts := make([]string, 0, len(columns))
	for i, column := range columns {
		cell := ""
		if i < len(cells) {
			cell = cells[i]
		}
		cellWidth := column.Width
		if cellWidth == 0 {
			cellWidth = flex
		}
		if column.Right {
			parts = append(parts, th.FitLeft(cell, cellWidth))
		} else {
			parts = append(parts, th.Fit(cell, cellWidth))
		}
	}
	return strings.Join(parts, Gap(Space2))
}

// ---------------------------------------------------------------- Input ---

// InputCell is one grapheme of an input value.
type InputCell struct {
	Text     string
	Cursor   bool
	Selected bool
}

// InputText renders the visible cells of an input value. The cursor cell is
// drawn in reverse video and selected cells with the selection style; hidden
// text on either side is announced with an ellipsis.
func (th *Theme) InputText(cells []InputCell, hiddenLeft, hiddenRight bool) string {
	var b strings.Builder
	if hiddenLeft {
		b.WriteString(th.Text.Subtle.Render(th.Sym.Ellipsis))
	}
	for _, cell := range cells {
		switch {
		case cell.Selected:
			b.WriteString(th.Text.Selection.Render(cell.Text))
		case cell.Cursor:
			b.WriteString(th.Text.Cursor.Render(cell.Text))
		default:
			b.WriteString(cell.Text)
		}
	}
	if hiddenRight {
		b.WriteString(th.Text.Subtle.Render(th.Sym.Ellipsis))
	}
	return b.String()
}

// InputOverflowWidth is the number of cells one hidden-text marker takes.
func (th *Theme) InputOverflowWidth() int {
	return ansi.StringWidth(th.Sym.Ellipsis)
}

// Placeholder renders hint text shown in place of an empty value.
func (th *Theme) Placeholder(text string) string {
	return th.Text.Placeholder.Render(text)
}

// Input renders a one-line boxed input field as three lines. Value is already
// rendered, usually with InputText.
func (th *Theme) Input(title, value string, width int, state State) []string {
	return th.Panel(Panel{Title: title, Rows: []string{value}, Width: width, State: state})
}

// --------------------------------------------------------------- Button ---

// Button renders an action as "[ label ]", or as a capsule on a painted
// theme. The focused button is filled with the selection style, or the danger
// style when danger is set.
func (th *Theme) Button(label string, state State, danger bool) string {
	inner := Gap(Space1) + label + Gap(Space1)
	if th.Painted() {
		switch {
		case state == StateDisabled:
			return th.Text.Disabled.Render(inner)
		case state != StateFocus && state != StateSelected:
			return th.Text.ButtonRest.Render(inner)
		case danger:
			return th.Text.Danger.Render(inner)
		default:
			return th.Text.Selection.Render(inner)
		}
	}
	switch state {
	case StateFocus, StateSelected:
		if th.plain() {
			return "[" + th.Sym.Cursor + label + Gap(Space1) + "]"
		}
		if danger {
			inner = th.Text.Danger.Render(inner)
		} else {
			inner = th.Text.Selection.Render(inner)
		}
	case StateDisabled:
		return th.Text.Disabled.Render("[" + inner + "]")
	default:
		inner = th.Text.Muted.Render(inner)
	}
	return "[" + inner + "]"
}

// Buttons lays buttons out on one line with a Space2 gap.
func Buttons(buttons ...string) string {
	return strings.Join(buttons, Gap(Space2))
}

// ----------------------------------------------------------------- Tabs ---

// Tabs renders a tab strip; the active tab is accent, bold and underlined.
func (th *Theme) Tabs(labels []string, active int) string {
	tabs := make([]string, len(labels))
	for i, label := range labels {
		if th.Painted() {
			style := th.Text.Muted
			if i == active {
				style = th.Text.Keycap
			}
			tabs[i] = style.Render(Gap(Space1) + label + Gap(Space1))
		} else if i == active && th.plain() {
			tabs[i] = "[" + label + "]"
		} else if i == active {
			tabs[i] = th.Text.TabActive.Render(label)
		} else {
			tabs[i] = th.Text.Muted.Render(label)
		}
	}
	if th.Painted() {
		return strings.Join(tabs, Gap(Space1))
	}
	return strings.Join(tabs, Gap(Space2))
}

// ---------------------------------------------------------------- Toast ---

// Toast renders a transient notification as a three-line box no wider than
// maxWidth, colored by tone.
func (th *Theme) Toast(tone Tone, symbol, text string, maxWidth int) []string {
	label := symbol + " " + text
	width := min(max(PanelChromeWidth+1, ansi.StringWidth(label)+PanelChromeWidth), max(PanelChromeWidth+1, maxWidth))
	style := th.Tone(tone, true)
	sym := th.Sym
	fill := strings.Repeat(sym.Horizontal, width-2)
	label = th.Fit(label, width-PanelChromeWidth)
	if th.Painted() {
		blank := th.On(SurfaceRaised, "", width)
		return []string{blank, th.On(SurfaceRaised, Gap(PanelChromeWidth/2)+style.Render(label), width), blank}
	}
	return []string{
		style.Render(sym.TopLeft + fill + sym.TopRight),
		style.Render(sym.Vertical) + Gap(Space1) + style.Render(label) + Gap(Space1) + style.Render(sym.Vertical),
		style.Render(sym.BottomLeft + fill + sym.BottomRight),
	}
}

// ---------------------------------------------------- Spinner / progress ---

// Spinner returns the spinner glyph for an animation frame.
func (th *Theme) Spinner(frame int) string {
	frames := th.Sym.Spinner
	if frame < 0 {
		frame = -frame
	}
	return frames[frame%len(frames)]
}

// Progress renders a done/total bar of width cells followed by its count.
func (th *Theme) Progress(done, total, width int) string {
	count := " " + strconv.Itoa(done) + "/" + strconv.Itoa(total)
	barWidth := max(1, width-len(count))
	filled := 0
	if total > 0 {
		filled = min(barWidth, max(0, done)*barWidth/total)
	}
	return th.Text.Accent.Render(strings.Repeat(th.Sym.BarFull, filled)) +
		th.Text.Subtle.Render(strings.Repeat(th.Sym.BarEmpty, barWidth-filled)) +
		th.Text.Muted.Render(count)
}

// ---------------------------------------------------------- Empty state ---

// EmptyState renders a heading and indented hint lines for a list that has
// nothing to show.
func (th *Theme) EmptyState(title string, hints ...string) []string {
	lines := []string{th.Text.Strong.Render(title)}
	for _, hint := range hints {
		lines = append(lines, Indent(th.Text.Muted.Render(hint)))
	}
	return lines
}

// Section renders a section heading inside a panel or modal.
func (th *Theme) Section(title string) string {
	return th.Text.Title.Render(title)
}

// Field renders a "label value" line with the label padded to labelWidth.
func (th *Theme) Field(label, value string, labelWidth int) string {
	return th.Text.Muted.Render(PadRight(label, labelWidth)) + Gap(Space1) + value
}

// ------------------------------------------------------------- Help bar ---

// Hint is one shortcut: a key and what it does. A hint without a key is a
// plain mode label.
type Hint struct {
	Key   string
	Label string
}

// KeyHint renders one shortcut inline as "key label".
func (th *Theme) KeyHint(key, label string) string {
	if label == "" {
		return th.Text.Key.Render(key)
	}
	return th.Text.Key.Render(key) + Gap(Space1) + th.Text.Muted.Render(label)
}

// KeyToken returns a shortcut key as shown in the help bar without painted
// surfaces. A keycap takes the same number of cells.
func KeyToken(key string) string {
	return "[" + key + "]"
}

// HelpBarWidth returns the cells the hints need without truncating labels.
func HelpBarWidth(hints []Hint) int {
	width := Space1
	for i, hint := range hints {
		if i > 0 {
			width += Space2
		}
		if hint.Key != "" {
			width += ansi.StringWidth(KeyToken(hint.Key))
			if hint.Label != "" {
				width += Space1
			}
		}
		width += ansi.StringWidth(hint.Label)
	}
	return width
}

// HelpBar renders the shortcut bar shown on the last line: "[key] Label"
// pairs separated by Space2. When the hints are too wide the longest labels
// are shortened first; keys are never truncated.
func (th *Theme) HelpBar(hints []Hint, width int) string {
	if len(hints) == 0 {
		return th.On(SurfaceCard, "", width)
	}
	labelWidths := fitHintLabels(hints, width)
	var b strings.Builder
	b.WriteString(Gap(Space1))
	for i, hint := range hints {
		if i > 0 {
			b.WriteString(Gap(Space2))
		}
		if hint.Key != "" {
			b.WriteString(th.Keycap(hint.Key))
		}
		label := th.Truncate(hint.Label, labelWidths[i])
		if label != "" {
			if hint.Key != "" {
				b.WriteString(Gap(Space1))
			}
			b.WriteString(th.Text.Muted.Render(label))
		}
	}
	return th.On(SurfaceCard, b.String(), width)
}

func fitHintLabels(hints []Hint, width int) []int {
	labelWidths := make([]int, len(hints))
	fixed := Space1 + max(0, len(hints)-1)*Space2
	total := 0
	for i, hint := range hints {
		if hint.Key != "" {
			fixed += ansi.StringWidth(KeyToken(hint.Key))
			if hint.Label != "" {
				fixed += Space1
			}
		}
		labelWidths[i] = ansi.StringWidth(hint.Label)
		total += labelWidths[i]
	}
	available := max(0, width-fixed)
	for total > available {
		longest := -1
		for i, labelWidth := range labelWidths {
			if labelWidth > 0 && (longest == -1 || labelWidth > labelWidths[longest]) {
				longest = i
			}
		}
		if longest == -1 {
			break
		}
		labelWidths[longest]--
		total--
	}
	return labelWidths
}
