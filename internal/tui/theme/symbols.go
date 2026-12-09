package theme

// Symbols is the single glyph set of the TUI. Every glyph has an ASCII
// fallback used when the terminal locale is not UTF-8.
type Symbols struct {
	// Status
	Success   string // ✓ finished successfully
	Failure   string // ✗ failed, error
	Warning   string // ⚠ needs attention
	Running   string // ● active (static form; rows animate with Spinner)
	Queued    string // ◌ waiting
	Idle      string // ○ nothing happened yet
	Skipped   string // – intentionally not run
	Cancelled string // ⊘ stopped by the user
	Sent      string // ↗ handed off to the terminal

	// Controls
	Cursor    string // › current row
	CursorBar string // ▌ current row, on a painted surface
	Prompt    string // ❯ command prompt
	Checked   string // ◆ target will run
	Unchecked string // ◇ target will not run
	Mixed     string // ◈ some children will run
	On        string // ● toggle on
	Off       string // ○ toggle off
	Locked    string // ◇ toggle unavailable
	Collapsed string // ▸ folded tree node
	Expanded  string // ▾ unfolded tree node
	Focus     string // ▸ focused panel marker (monochrome only)

	// Text
	Ellipsis  string // … truncation and hidden input
	Separator string // · inline separator
	Dash      string // — title separator and empty value
	Bullet    string // • nothing to scroll
	Up        string // ↑ more above
	Down      string // ↓ more below
	UpDown    string // ↕ more above and below

	// Box drawing
	TopLeft, TopRight, BottomLeft, BottomRight string
	Horizontal, Vertical                       string

	// Progress bar
	BarFull, BarEmpty string
	Meter             string // ▇ one cell of a duration meter

	Spinner []string
}

var unicodeSymbols = Symbols{
	Success: "✓", Failure: "✗", Warning: "⚠", Running: "●", Queued: "◌",
	Idle: "○", Skipped: "–", Cancelled: "⊘", Sent: "↗",
	Cursor: "›", CursorBar: "▌", Prompt: "❯", Checked: "◆", Unchecked: "◇", Mixed: "◈",
	On: "●", Off: "○", Locked: "◇",
	Collapsed: "▸", Expanded: "▾", Focus: "▸",
	Ellipsis: "…", Separator: "·", Dash: "—", Bullet: "•",
	Up: "↑", Down: "↓", UpDown: "↕",
	TopLeft: "╭", TopRight: "╮", BottomLeft: "╰", BottomRight: "╯",
	Horizontal: "─", Vertical: "│",
	BarFull: "━", BarEmpty: "─", Meter: "▇",
	Spinner: []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"},
}

var asciiSymbols = Symbols{
	Success: "+", Failure: "x", Warning: "!", Running: "*", Queued: ".",
	Idle: "o", Skipped: "-", Cancelled: "/", Sent: ">",
	Cursor: ">", CursorBar: "|", Prompt: ">", Checked: "x", Unchecked: "o", Mixed: "-",
	On: "*", Off: "o", Locked: "#",
	Collapsed: "+", Expanded: "-", Focus: ">",
	Ellipsis: "...", Separator: "|", Dash: "-", Bullet: "-",
	Up: "^", Down: "v", UpDown: "^v",
	TopLeft: "+", TopRight: "+", BottomLeft: "+", BottomRight: "+",
	Horizontal: "-", Vertical: "|",
	BarFull: "=", BarEmpty: "-", Meter: "#",
	Spinner: []string{"|", "/", "-", "\\"},
}

// SpinnerCycle is the period frame counters wrap on. It is a multiple of both
// spinner lengths, so the animation never skips when the counter wraps.
const SpinnerCycle = 20

func symbolsFor(unicode bool) Symbols {
	if unicode {
		return unicodeSymbols
	}
	return asciiSymbols
}

// Sep returns the inline separator padded with one space on each side.
func (s Symbols) Sep() string {
	return " " + s.Separator + " "
}

// Checkbox returns the selection mark of a list row.
func (s Symbols) Checkbox(selected, partial bool) string {
	switch {
	case selected:
		return s.Checked
	case partial:
		return s.Mixed
	default:
		return s.Unchecked
	}
}

// Scroll returns the marker describing what is hidden above and below.
func (s Symbols) Scroll(above, below bool) string {
	switch {
	case above && below:
		return s.Up + s.Down
	case above:
		return s.Up
	case below:
		return s.Down
	default:
		return s.Bullet
	}
}
