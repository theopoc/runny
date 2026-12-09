package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/theopoc/runny/internal/core"
	"github.com/theopoc/runny/internal/history"
	"github.com/theopoc/runny/internal/tui/theme"
)

// screenView is one of the three top-level views listed in the header.
type screenView uint8

const (
	viewRun screenView = iota
	viewHistory
	viewOptions
)

var headerTabs = []theme.HeaderTab{
	{Key: "1", Label: "Run"},
	{Key: "2", Label: "History"},
	{Key: "3", Label: "Options"},
}

// Screen layout, in rows.
const (
	// spaciousHeight is the terminal height from which blank rows separate
	// the header, the body and the footer.
	spaciousHeight = 26
	// minPanelHeight keeps the cards usable while the command wraps.
	minPanelHeight = 8
	// commandBarMaxRows bounds the command bar while a long command wraps.
	commandBarMaxRows = 4
	// chipsMinWidth is the width from which the command bar shows settings.
	chipsMinWidth = 80
)

func (m Model) activeView() screenView {
	switch {
	case m.ShowHistory:
		return viewHistory
	case m.ShowOptions:
		return viewOptions
	default:
		return viewRun
	}
}

// showRunView closes History and Options, which returns to the Run view.
func (m *Model) showRunView() {
	m.ShowHistory = false
	m.ShowOptions = false
}

// showHistoryView and showOptionsView show messages in their own chrome:
// both start without one left by another view.
func (m *Model) showHistoryView() {
	m.ShowOptions = false
	m.Notice, m.RunError = "", ""
	m.openHistory()
}

func (m *Model) showOptionsView() {
	m.ShowHistory = false
	m.ShowOptions = true
	m.Notice, m.RunError = "", ""
	m.normalizeOptionsSelection()
}

// windowSize is the terminal size with the defaults used before the first
// size message.
func (m Model) windowSize() (width, height int) {
	width, height = m.Width, m.Height
	if width == 0 {
		width = 80
	}
	if height < theme.MinHeight {
		height = theme.MinHeight
	}
	return width, height
}

// spacious reports whether blank rows separate the regions of the screen.
func (m Model) spacious(height int) bool {
	return height >= spaciousHeight
}

func (m Model) blankRows(height int) int {
	if m.spacious(height) {
		return 1
	}
	return 0
}

// headRows is the header and the blank row under it.
func (m Model) headRows(height int) int {
	return 1 + m.blankRows(height)
}

// bottomRows is the footer and the blank row above it.
func (m Model) bottomRows(height int) int {
	return 1 + m.blankRows(height)
}

// runTopRows is the number of rows above the cards of the Run view: header,
// command bar, progress and counters.
func (m Model) runTopRows(width, height int) int {
	return m.headRows(height) + m.commandBarRows(width) + 2 + m.blankRows(height)
}

// viewBodyHeight is the height History and Options have under the header.
func (m Model) viewBodyHeight(height int) int {
	return max(minPanelHeight, height-m.headRows(height)-m.bottomRows(height))
}

func (m Model) panelDimensions(width int, height int) (panelHeight int, leftWidth int, rightWidth int) {
	if height < theme.MinHeight {
		height = theme.MinHeight
	}
	leftWidth, rightWidth = panelWidths(width, m.panelSplitWidth, m.panelSplitBasis)
	panelHeight = max(minPanelHeight, height-m.runTopRows(width, height)-m.bottomRows(height))
	return panelHeight, leftWidth, rightWidth
}

// panelTop is the screen row of the first line of the cards.
func (m Model) panelTop() int {
	return m.runTopRows(m.Width, m.Height)
}

func displayDir(dir string) string {
	if dir == "" {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rel, err := filepath.Rel(home, dir); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if rel == "." {
				return "~"
			}
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(dir)
}

func (m Model) renderHeader(width int) string {
	th := m.th
	right := th.Keycap("?")
	if width >= theme.BreakCompact {
		right += theme.Gap(theme.Space1) + th.Text.Muted.Render("help")
		if m.dir != "" {
			right = th.Text.Subtle.Render(th.TruncateStart(m.dir, width/3)) + theme.Gap(theme.Space2) + right
		}
	}
	return th.Header(theme.Header{App: "runny", Tabs: headerTabs, Active: int(m.activeView()), Right: right, Width: width})
}

// renderRunTop renders everything above the cards of the Run view.
func (m Model) renderRunTop(width, height int) []string {
	rows := []string{m.renderHeader(width)}
	blank := theme.Gap(width)
	if m.spacious(height) {
		rows = append(rows, blank)
	}
	rows = append(rows, m.renderCommandBar(width)...)
	rows = append(rows, m.renderProgress(width), m.renderCounters(width))
	if m.spacious(height) {
		rows = append(rows, blank)
	}
	return rows
}

// commandPromptWidth is the width of the prompt and its margins.
const commandPromptWidth = theme.Space1 + 1 + theme.Space1

func (m Model) commandInputWidth(width int) int {
	return max(1, width-commandPromptWidth-commandScrollWidth-theme.Space1)
}

// commandScrollWidth is the room kept at the end of the command bar for the
// scroll marker of a long command.
const commandScrollWidth = 2

// commandBarRows is the height of the command bar: one row, more while a long
// command is edited.
func (m Model) commandBarRows(width int) int {
	if !m.ShowCommand {
		return 1
	}
	rows, _, _ := m.renderWrappedCommandInput(m.commandInputWidth(width), commandBarMaxRows)
	return max(1, len(rows))
}

func (m Model) renderCommandBar(width int) []string {
	th := m.th
	promptStyle := th.Text.Key
	if m.RunError != "" && strings.TrimSpace(m.Command) == "" {
		promptStyle = th.Tone(theme.ToneError, true)
	}
	lead := theme.Gap(theme.Space1) + promptStyle.Render(th.Sym.Prompt) + theme.Gap(theme.Space1)
	if m.ShowCommand {
		return m.renderCommandEditor(lead, width)
	}
	command := strings.TrimSpace(m.Command)
	text := th.Placeholder("no command yet")
	if command != "" {
		text = th.Text.Strong.Render(command)
	}
	// Narrow terminals keep the execution mode in one short chip.
	chips := th.Chip(string(m.mode())+"/"+m.workersLabel()) + theme.Gap(theme.Space1)
	if width >= chipsMinWidth {
		chips = th.Capsules(
			th.Chip(string(m.mode())),
			th.Chip("workers "+m.workersLabel()),
			th.Chip("fail-fast "+ternary(m.FailFast, "on", "off")),
		) + theme.Gap(theme.Space1)
	}
	return []string{th.On(theme.SurfaceCard, th.Between(lead+text, chips, width), width)}
}

// workersLabel is the number of parallel runs as shown to the user.
func (m Model) workersLabel() string {
	if m.mode() == core.ModeSerial {
		return "1"
	}
	return m.sessionWorkersLabel()
}

// renderCommandEditor renders the command bar while the command is edited:
// the wrapped input, the completion of the best history match, and a mode
// label.
func (m Model) renderCommandEditor(lead string, width int) []string {
	th := m.th
	inputWidth := m.commandInputWidth(width)
	rows, hiddenAbove, hiddenBelow := m.renderWrappedCommandInput(inputWidth, commandBarMaxRows)
	if len(rows) == 0 {
		rows = []string{""}
	}
	// The suggestion list covers the counters row, so the editor reports its
	// own messages.
	hint := th.Text.Accent.Render("editing command")
	switch {
	case m.RunError != "" && strings.TrimSpace(m.Command) == "":
		hint = th.ErrorMessage(m.RunError)
	case m.Notice != "":
		hint = th.Message(theme.ToneInfo, m.Notice)
	}
	if hiddenAbove || hiddenBelow {
		hint = th.Text.Subtle.Render(th.Sym.Scroll(hiddenAbove, hiddenBelow))
	}
	lines := make([]string, 0, len(rows))
	for i, row := range rows {
		line := theme.Gap(commandPromptWidth) + row
		if i == 0 {
			line = lead + row
			if len(rows) == 1 {
				line += th.Text.Subtle.Render(m.commandGhost())
			}
			switch {
			case theme.Width(line)+theme.Space2+theme.Width(hint)+theme.Space1 <= width:
				line = th.Between(line, hint+theme.Gap(theme.Space1), width)
			case hiddenAbove || hiddenBelow:
				// The input leaves room for the scroll marker on a full row.
				line = theme.PadRight(line, width-theme.Width(hint)-theme.Space1) + hint
			}
		}
		lines = append(lines, th.On(theme.SurfaceCard, line, width))
	}
	return lines
}

// commandSuggestionLimit is the number of history matches listed under the
// command bar.
const commandSuggestionLimit = 5

// commandSuggestions returns the history commands matching what is typed:
// those starting with it first, then those containing it. With nothing typed
// they are the most recent commands.
func (m Model) commandSuggestions() []string {
	typed := strings.ToLower(strings.TrimSpace(m.Command))
	var prefixed, containing []string
	for _, command := range m.History {
		lower := strings.ToLower(command)
		switch {
		case strings.HasPrefix(lower, typed):
			prefixed = append(prefixed, command)
		case strings.Contains(lower, typed):
			containing = append(containing, command)
		}
	}
	matches := append(prefixed, containing...)
	return matches[:min(len(matches), commandSuggestionLimit)]
}

// commandCompletion is the history command tab completes to: the most recent
// one that extends what is typed.
func (m Model) commandCompletion() string {
	if m.Command == "" || m.hasCommandSelection() {
		return ""
	}
	editor := m.commandLineEditor()
	if editor.cursorPosition() != len(splitGraphemes(m.Command)) {
		return ""
	}
	for _, command := range m.History {
		if len(command) > len(m.Command) && strings.HasPrefix(command, m.Command) {
			return command
		}
	}
	return ""
}

// commandGhost is the part of the completion not typed yet.
func (m Model) commandGhost() string {
	completion := m.commandCompletion()
	if completion == "" {
		return ""
	}
	return completion[len(m.Command):]
}

// acceptCommandCompletion completes the command with the best history match.
func (m *Model) acceptCommandCompletion() bool {
	completion := m.commandCompletion()
	if completion == "" {
		return false
	}
	m.Command = completion
	m.moveCommandCursorToEnd()
	m.resetCommandHistoryNavigation()
	return true
}

// commandRunStats summarizes the recorded runs of one command.
func (m Model) commandRunStats(command string) (count int, latest history.RunEntry, ok bool) {
	for _, run := range m.RunHistory {
		if run.Command != command {
			continue
		}
		if count == 0 {
			latest, ok = run, true
		}
		count++
	}
	return count, latest, ok
}

func runCountLabel(count int) string {
	if count == 1 {
		return "1 run"
	}
	return strconv.Itoa(count) + " runs"
}

// Suggestion list layout.
const (
	suggestionMaxWidth   = 68
	suggestionRunsWidth  = 8
	suggestionWhenWidth  = 6
	suggestionStatusCols = suggestionRunsWidth + theme.Space2 + suggestionWhenWidth
)

// overlayCommandSuggestions dims everything under the command bar and drops
// the history matches from it.
func (m Model) overlayCommandSuggestions(lines []string, width, height int) []string {
	th := m.th
	top := m.headRows(height) + m.commandBarRows(width)
	for i := top; i < len(lines); i++ {
		lines[i] = th.Dim(lines[i])
	}
	matches := m.commandSuggestions()
	if len(matches) == 0 {
		return lines
	}
	boxWidth := min(width, suggestionMaxWidth)
	contentWidth := boxWidth - theme.PanelChromeWidth
	completion := m.commandCompletion()
	rows := make([]string, 0, len(matches))
	for _, command := range matches {
		// The current row is what tab completes to, or the command already
		// in the editor: enter never runs another row.
		current := command == completion || (completion == "" && command == m.Command)
		status := ""
		if count, latest, ok := m.commandRunStats(command); ok {
			status = th.Text.Muted.Render(theme.PadLeft(runCountLabel(count), suggestionRunsWidth)) + theme.Gap(theme.Space2) +
				theme.PadRight(m.historyResultMark(latest)+" "+th.Text.Muted.Render(formatHistoryTime(latest.Time)), suggestionWhenWidth)
		}
		line := th.Between(th.CursorPrefix(current)+command, status, contentWidth)
		if contentWidth < suggestionStatusCols+theme.Space2+12 {
			line = th.CursorPrefix(current) + command
		}
		rows = append(rows, th.ListRow(line, contentWidth, rowState(current)))
	}
	modal := th.Modal(theme.Modal{
		Title: "From history",
		Aside: th.Text.Subtle.Render(matchCountLabel(len(matches))),
		Rows:  rows,
		Outer: boxWidth,
	})
	if top+len(modal) > len(lines) {
		return lines
	}
	return theme.OverlayAt(lines, modal, 0, top)
}

func matchCountLabel(count int) string {
	if count == 1 {
		return "1 match"
	}
	return strconv.Itoa(count) + " matches"
}

// historyResultMark is the outcome of a run as a single colored symbol.
func (m Model) historyResultMark(run history.RunEntry) string {
	switch {
	case run.Failed > 0:
		return m.renderStatus(core.StatusFailed, m.th.Sym.Failure)
	case run.Cancelled > 0:
		return m.renderStatus(core.StatusCancelled, m.th.Sym.Cancelled)
	case run.Succeeded > 0:
		return m.renderStatus(core.StatusSucceeded, m.th.Sym.Success)
	default:
		return m.th.Text.Subtle.Render(m.th.Sym.Dash)
	}
}

// progressOrder is the order of statuses in the progress bar and the
// counters: what is settled first, then what is still moving.
var progressOrder = []core.Status{
	core.StatusSucceeded,
	core.StatusFailed,
	core.StatusCancelled,
	core.StatusRunning,
	core.StatusSkipped,
	core.StatusQueued,
}

// counterOrder is the order of the status pills.
var counterOrder = []core.Status{
	core.StatusRunning,
	core.StatusQueued,
	core.StatusSucceeded,
	core.StatusFailed,
	core.StatusCancelled,
	core.StatusSkipped,
}

// renderProgress renders the run as one segment per status.
func (m Model) renderProgress(width int) string {
	stats := m.statusCounts()
	segments := make([]theme.Segment, 0, len(progressOrder))
	for _, status := range progressOrder {
		segments = append(segments, theme.Segment{Tone: m.statusView(status).tone, Count: stats[status]})
	}
	return m.th.Segments(segments, width)
}

// renderCounters renders the line under the progress bar: one pill per
// status on the left, the state of the run or the last message on the right.
func (m Model) renderCounters(width int) string {
	th := m.th
	stats := m.statusCounts()
	pills := func(compact bool) string {
		parts := make([]string, 0, len(counterOrder)+1)
		if m.RunError != "" {
			parts = append(parts, th.Pill(theme.ToneError, th.Sym.Failure+" "+m.RunError))
		}
		for _, status := range counterOrder {
			if stats[status] == 0 {
				continue
			}
			view := m.statusView(status)
			symbol := view.symbol
			if status == core.StatusRunning {
				symbol = th.Spinner(m.spinnerFrame)
			}
			label := symbol + " " + strconv.Itoa(stats[status])
			if !compact {
				label += " " + view.label
			}
			parts = append(parts, th.Pill(view.tone, label))
		}
		if len(parts) == 0 || (m.RunError != "" && len(parts) == 1) {
			parts = append(parts, th.Pill(theme.ToneSubtle, m.selectionLabel()))
		}
		return th.Capsules(parts...)
	}
	right := m.runStateLabel()
	// An error takes the place of the notice.
	notice := m.Notice != "" && m.RunError == ""
	if notice {
		right = th.Message(theme.ToneInfo, m.Notice)
	}
	fits := func(left string) bool {
		return theme.Width(left)+theme.Space2+theme.Width(right) <= width
	}
	left := pills(false)
	if !fits(left) {
		left = pills(true)
	}
	if !fits(left) && notice {
		// A whole message matters more than the counters it does not fit
		// beside; a message that would be cut gives way to them.
		if theme.Width(right)+theme.Space1 <= width {
			return th.Fit(theme.Gap(theme.Space1)+right, width)
		}
		right = m.runStateLabel()
		if left = pills(false); !fits(left) {
			left = pills(true)
		}
	}
	if !fits(left) {
		return th.Fit(left, width)
	}
	return th.Between(left, right, width)
}

func (m Model) selectionLabel() string {
	selected := 0
	for _, target := range m.Targets {
		if target.Selected {
			selected++
		}
	}
	return fmt.Sprintf("%d of %d selected", selected, len(m.Targets))
}

// runStateLabel describes the run in a few words: ready, running or complete.
func (m Model) runStateLabel() string {
	th := m.th
	switch {
	case m.hasActiveRuns():
		if elapsed := m.runElapsed(); elapsed != "" {
			return th.Text.Muted.Render(elapsed + " elapsed")
		}
		return th.Text.Muted.Render("running")
	case !m.RunEnded.IsZero():
		label := "run complete"
		if duration := formatExecutionDuration(m.RunStarted, m.RunEnded); duration != "-" {
			label += th.Sym.Sep() + duration
		}
		return th.Text.Muted.Render(label)
	case len(m.Targets) == 0:
		return th.Text.Muted.Render("nothing to run")
	default:
		return th.Text.Muted.Render("ready")
	}
}

func (m Model) runElapsed() string {
	if m.RunStarted.IsZero() {
		return ""
	}
	now := time.Now()
	if m.now != nil {
		now = m.now()
	}
	if duration := formatExecutionDuration(m.RunStarted, now); duration != "-" {
		return duration
	}
	return ""
}

// targetSeconds is how long a target ran, or has been running, in seconds.
func (m Model) targetSeconds(targetID string) float64 {
	started := m.TargetStarted[targetID]
	if started.IsZero() {
		return 0
	}
	ended := m.TargetEnded[targetID]
	if ended.IsZero() {
		if m.Status[targetID] != core.StatusRunning {
			return 0
		}
		ended = time.Now()
		if m.now != nil {
			ended = m.now()
		}
	}
	return max(0, ended.Sub(started).Seconds())
}

// longestTargetSeconds is the scale of the duration meters.
func (m Model) longestTargetSeconds() float64 {
	longest := 0.0
	for _, target := range m.Targets {
		longest = max(longest, m.targetSeconds(target.ID))
	}
	return longest
}

// renderEmptyOutput fills the output card while the target has printed
// nothing: what will run, or that the run is waiting.
func (m Model) renderEmptyOutput(target core.Target, width, height int) []string {
	th := m.th
	lines := []string{th.Text.TitleRest.Render("No output yet")}
	switch status := m.Status[target.ID]; {
	case status == core.StatusRunning || status == core.StatusQueued:
		lines = append(lines, th.Text.Subtle.Render("waiting for "+target.RelPath))
	case m.DisableLogging:
		lines = append(lines, th.Text.Subtle.Render("capture output is off"))
	case strings.TrimSpace(m.Command) == "":
		lines = append(lines, th.Keycap(":")+theme.Gap(theme.Space1)+th.Text.Subtle.Render("types a command"))
	case status == core.StatusIdle || status == "":
		selected := 0
		for _, candidate := range m.Targets {
			if candidate.Selected {
				selected++
			}
		}
		hint := th.Keycap("enter") + theme.Gap(theme.Space1) + th.Text.Subtle.Render("runs") + theme.Gap(theme.Space1) +
			th.Text.Key.Render(th.Truncate(strings.TrimSpace(m.Command), max(8, width/3))) +
			th.Text.Subtle.Render(fmt.Sprintf(" in %d %s", selected, plural(selected, "directory", "directories")))
		switch {
		case selected == 0:
			// Nothing would run: point at the selection instead.
			hint = th.Keycap("space") + theme.Gap(theme.Space1) + th.Text.Subtle.Render("selects a target to run")
		case theme.Width(hint) > width:
			hint = th.Keycap("enter") + theme.Gap(theme.Space1) + th.Text.Subtle.Render("runs the command")
		}
		lines = append(lines, hint)
	}
	return theme.CenterBlock(lines, width, height)
}

// wrapWords wraps text at spaces to lines of at most width cells.
func wrapWords(text string, width int) []string {
	width = max(1, width)
	var lines []string
	line := ""
	for _, word := range strings.Fields(text) {
		switch {
		case line == "":
			line = word
		case theme.Width(line)+1+theme.Width(word) <= width:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}
