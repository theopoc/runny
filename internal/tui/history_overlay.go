package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/theopoc/runny/internal/core"
	"github.com/theopoc/runny/internal/history"
	"github.com/theopoc/runny/internal/logs"
	"github.com/theopoc/runny/internal/tui/theme"
)

type historyTab uint8

const (
	historyTabRuns historyTab = iota
	historyTabCommands
)

type historyDepth uint8

const (
	historyDepthRuns historyDepth = iota
	historyDepthTargets
	historyDepthLogs
)

func (m *Model) openHistory() {
	m.ShowHistory = true
	m.HistoryTab = historyTabRuns
	m.HistoryDepth = historyDepthRuns
	m.HistoryPos = 0
	m.HistoryTargetPos = 0
	m.HistoryShowAll = false
	m.HistoryDetailOffset = 0
}

func (m *Model) resetHistoryPositions() {
	m.HistoryPos = 0
	m.HistoryCommandPos = 0
	m.HistoryTargetPos = 0
	m.HistoryDetailOffset = 0
}

func (m Model) hasHistorySelection() bool {
	if m.HistoryTab == historyTabCommands {
		return len(m.filteredHistoryCommands()) > 0
	}
	if m.HistoryDepth == historyDepthTargets {
		return len(m.visibleHistoryTargets()) > 0
	}
	return len(m.filteredHistoryRuns()) > 0
}

func (m *Model) moveHistorySelection(delta int) {
	switch {
	case m.HistoryTab == historyTabCommands:
		m.HistoryCommandPos = clampHistoryIndex(m.HistoryCommandPos+delta, len(m.filteredHistoryCommands()))
	case m.HistoryDepth == historyDepthTargets:
		m.HistoryTargetPos = clampHistoryIndex(m.HistoryTargetPos+delta, len(m.visibleHistoryTargets()))
		m.HistoryDetailOffset = 0
	case m.HistoryDepth == historyDepthLogs:
		m.syncHistoryLogViewport()
		if delta < 0 {
			m.historyLogViewport.ScrollUp(-delta)
		} else {
			m.historyLogViewport.ScrollDown(delta)
		}
	case m.HistoryDepth == historyDepthRuns:
		m.HistoryPos = clampHistoryIndex(m.HistoryPos+delta, len(m.filteredHistoryRuns()))
		m.HistoryTargetPos = 0
	}
}

func (m Model) activateHistorySelection() (tea.Model, tea.Cmd) {
	if m.HistoryTab == historyTabCommands {
		commands := m.filteredHistoryCommands()
		if len(commands) == 0 {
			m.RunError = "no history command matches"
			return m, nil
		}
		m.Command = commands[clampHistoryIndex(m.HistoryCommandPos, len(commands))]
		m.moveCommandCursorToEnd()
		m.RunError = ""
		m.ShowHistory = false
		m.openCommandOverlay()
		return m, nil
	}
	if _, ok := m.selectedHistoryRun(); !ok {
		m.RunError = "no project run matches"
		return m, nil
	}
	switch m.HistoryDepth {
	case historyDepthRuns:
		m.HistoryDepth = historyDepthTargets
		run, _ := m.selectedHistoryRun()
		m.HistoryShowAll = historyHasChanges(run.Targets)
		m.HistoryTargetPos = 0
		m.HistoryDetailOffset = 0
	case historyDepthTargets:
		return m.openSelectedHistoryLog()
	}
	return m, nil
}

func (m Model) openSelectedHistoryLog() (tea.Model, tea.Cmd) {
	run, runOK := m.selectedHistoryRun()
	target, targetOK := m.selectedHistoryTarget()
	if !runOK || !targetOK {
		m.RunError = "no historical target selected"
		return m, nil
	}
	m.HistoryDepth = historyDepthLogs
	m.HistoryLog = ""
	m.HistoryLogError = ""
	m.HistoryLogLoading = false
	m.historyLogViewport.SetContentLines(nil)
	m.historyLogViewport.SetYOffset(0)
	m.historyLogRunID = run.LogID
	m.historyLogTargetID = target.ID
	if run.LogID == "" {
		m.HistoryLogError = "logs unavailable; run with --save-logs to retain output"
		return m, nil
	}
	m.HistoryLogLoading = true
	root := m.LogRoot
	runID := run.LogID
	targetID := target.ID
	load := func() tea.Msg {
		content, err := logs.ReadPersisted(root, runID, targetID)
		return historyLogLoadedMsg{runID: runID, targetID: targetID, content: content, err: err}
	}
	return m, tea.Batch(load, m.startSpinner())
}

func (m *Model) applyHistoryLogLoaded(loaded historyLogLoadedMsg) {
	if loaded.runID != m.historyLogRunID || loaded.targetID != m.historyLogTargetID {
		return
	}
	m.HistoryLogLoading = false
	if loaded.err != nil {
		m.HistoryLog = ""
		m.HistoryLogError = loaded.err.Error()
		return
	}
	m.HistoryLog = loaded.content
	m.HistoryLogError = ""
	m.syncHistoryLogViewport()
}

func (m Model) reuseSelectedHistoryRun() (tea.Model, tea.Cmd) {
	run, ok := m.selectedHistoryRun()
	if !ok {
		m.RunError = "no project run matches"
		return m, nil
	}
	m.Command = run.Command
	m.moveCommandCursorToEnd()
	m.RunError = ""
	m.ShowHistory = false
	m.openCommandOverlay()
	return m, nil
}

func (m *Model) prepareHistoricalRerun() {
	if m.hasActiveRuns() {
		m.Notice = "finish or cancel active run before rerun failed"
		return
	}
	run, ok := m.selectedHistoryRun()
	if !ok {
		m.Notice = "no project run selected"
		return
	}
	failed := make(map[string]bool)
	for _, target := range run.Targets {
		if target.Status == core.StatusFailed {
			failed[target.ID] = true
		}
	}
	targets := make([]core.Target, 0, len(failed))
	for _, target := range m.Targets {
		if failed[target.ID] {
			target.Selected = true
			targets = append(targets, target)
		}
	}
	if len(targets) == 0 {
		m.Notice = "no historical failed targets exist in current project"
		return
	}
	m.confirmRunCommand = run.Command
	m.confirmRunTargets = targets
	m.ShowHistory = false
	m.ConfirmRun = true
}

func (m Model) confirmedRunTargetCount() int {
	if len(m.confirmRunTargets) > 0 {
		return len(m.confirmRunTargets)
	}
	return m.failedCount()
}

func (m Model) confirmedRunCommand() string {
	if m.confirmRunCommand != "" {
		return m.confirmRunCommand
	}
	if command := strings.TrimSpace(m.Command); command != "" {
		return command
	}
	return m.th.Placeholder("(not set)")
}

func (m Model) confirmedRunTargetSummary(width int) string {
	if len(m.confirmRunTargets) == 0 {
		return m.statusTargetSummary(core.StatusFailed, width)
	}
	paths := make([]string, 0, len(m.confirmRunTargets))
	for _, target := range m.confirmRunTargets {
		paths = append(paths, target.RelPath)
	}
	return m.th.Truncate(strings.Join(paths, ", "), width)
}

func (m Model) historyFooterKeys() ([]string, []string) {
	global := []string{"[ ] tabs", "? keymap"}
	if m.HistoryTab == historyTabCommands {
		context := []string{"/ search", "enter reuse", "up/down choose", "ctrl+u clear", "esc close"}
		if len(m.filteredHistoryCommands()) == 0 {
			context = []string{"/ search", "no command", "ctrl+u clear", "esc close"}
		}
		return global, context
	}
	switch m.HistoryDepth {
	case historyDepthTargets:
		toggle := "a show all"
		if m.HistoryShowAll {
			toggle = "a failures"
		}
		context := []string{"enter logs", "up/down target", "pgup/pgdn details", toggle, "r reuse", "esc back"}
		if len(m.visibleHistoryTargets()) == 0 {
			context = []string{toggle, "r reuse", "esc back"}
		}
		return global, context
	case historyDepthLogs:
		return global, []string{"up/down scroll", "r reuse", "esc back"}
	default:
		context := []string{"enter inspect", "R rerun failed", "r reuse", "/ search", "esc close"}
		if len(m.filteredHistoryRuns()) == 0 {
			context = []string{"/ search", "no run", "ctrl+u clear", "esc close"}
		}
		return global, context
	}
}

func (m *Model) clearConfirmedRun() {
	m.confirmRunCommand = ""
	m.confirmRunTargets = nil
}

// History view layout. On wide terminals the list and its details sit side
// by side; the list takes historyListShare percent of the width.
const (
	historySplitWidth = 100
	historyListShare  = 46
)

// historyLayout is the geometry of the History view cards.
type historyLayout struct {
	split                  bool
	listWidth, detailWidth int // outer widths; both the full width when not split
	cardHeight             int
}

func (m Model) historyLayout(width, height int) historyLayout {
	layout := historyLayout{listWidth: width, detailWidth: width}
	// The tab row and its spacer sit above the cards.
	layout.cardHeight = max(theme.PanelChromeHeight+2, m.viewBodyHeight(height)-1-m.blankRows(height))
	if width >= historySplitWidth {
		layout.split = true
		layout.listWidth = (width - theme.Space2) * historyListShare / 100
		layout.detailWidth = width - theme.Space2 - layout.listWidth
	}
	return layout
}

// rows is the number of content rows of a card.
func (l historyLayout) rows() int {
	return max(1, l.cardHeight-theme.PanelChromeHeight)
}

// renderHistoryView renders the History view above the footer: the tabs, the
// list of runs or commands, and the details of the current one.
func (m Model) renderHistoryView(width, height int) []string {
	lines := []string{m.renderHeader(width)}
	blank := theme.Gap(width)
	if m.spacious(height) {
		lines = append(lines, blank)
	}
	lines = append(lines, m.historyTabRow(width))
	if m.spacious(height) {
		lines = append(lines, blank)
	}
	layout := m.historyLayout(width, height)
	if layout.split {
		return append(lines, strings.Split(theme.Columns(m.historyListCard(layout), m.historyDetailCard(layout)), "\n")...)
	}
	if m.HistoryTab == historyTabRuns && m.HistoryDepth != historyDepthRuns {
		return append(lines, m.historyDetailCard(layout)...)
	}
	return append(lines, m.historyListCard(layout)...)
}

func (m Model) historyListCard(layout historyLayout) []string {
	th := m.th
	contentWidth := layout.listWidth - theme.PanelChromeWidth
	if m.HistoryTab == historyTabCommands {
		return th.Panel(theme.Panel{
			Title:  "Commands",
			Meta:   th.Text.Subtle.Render(fmt.Sprintf("%d", len(m.filteredHistoryCommands()))),
			Rows:   m.historyCommandListRows(contentWidth, layout.rows()),
			Width:  layout.listWidth,
			Height: layout.cardHeight,
			State:  theme.StateFocus,
		})
	}
	state := theme.StateNormal
	if m.HistoryDepth == historyDepthRuns {
		state = theme.StateFocus
	}
	return th.Panel(theme.Panel{
		Title:  "Runs",
		Meta:   th.Text.Subtle.Render(fmt.Sprintf("%d", len(m.filteredHistoryRuns()))),
		Rows:   m.historyRunListRows(contentWidth, layout.rows()),
		Width:  layout.listWidth,
		Height: layout.cardHeight,
		State:  state,
	})
}

func (m Model) historyDetailCard(layout historyLayout) []string {
	th := m.th
	contentWidth := layout.detailWidth - theme.PanelChromeWidth
	panel := theme.Panel{Width: layout.detailWidth, Height: layout.cardHeight, Well: true}
	switch {
	case m.HistoryTab == historyTabCommands:
		panel.Title = "Command"
		panel.Rows = m.historyCommandDetailRows(contentWidth, layout.rows())
	case m.HistoryDepth == historyDepthLogs:
		panel.Title = "Logs"
		panel.State = theme.StateFocus
		if target, ok := m.selectedHistoryTarget(); ok {
			panel.Meta = th.Truncate(target.RelPath, max(8, contentWidth/2))
		}
		panel.Aside = th.Text.Subtle.Render("esc back")
		panel.Rows = m.historyLogRows(contentWidth, layout.rows())
	default:
		panel.Title = "Diagnostic"
		if m.HistoryDepth == historyDepthTargets {
			panel.State = theme.StateFocus
			panel.Aside = th.Text.Subtle.Render("a " + ternary(m.HistoryShowAll, "failures only", "all targets"))
		}
		panel.Rows = m.historyDiagnosticRows(contentWidth, layout.rows())
	}
	return th.Panel(panel)
}

// historyTabRow renders the line above the History cards: the two tabs, or
// the path to the run being inspected, and the search on the right.
func (m Model) historyTabRow(width int) string {
	th := m.th
	filtering := m.HistoryFilter != ""
	left := theme.Gap(theme.Space1) + th.Tabs([]string{
		historyTabLabel("Runs", len(m.filteredHistoryRuns()), len(m.RunHistory), filtering),
		historyTabLabel("Commands", len(m.filteredHistoryCommands()), len(m.History), filtering),
	}, int(m.HistoryTab))
	right := th.Text.Subtle.Render("[ ] switch" + th.Sym.Sep() + "/ search")
	if run, ok := m.selectedHistoryRun(); ok && m.HistoryTab == historyTabRuns && m.HistoryDepth != historyDepthRuns {
		left = theme.Gap(theme.Space2) + th.Text.Muted.Render("Runs") + th.Text.Subtle.Render(" > ") +
			th.Text.Strong.Render(th.Truncate(run.Command, max(8, width/3))) + theme.Gap(theme.Space2) +
			m.historyResultLabel(run) + theme.Gap(theme.Space2) + th.Text.Subtle.Render(formatHistoryTime(run.Time))
		right = th.Text.Subtle.Render("esc back")
	}
	if filtering || m.HistorySearching {
		right = th.Text.Key.Render("/") + theme.Gap(theme.Space1) + m.HistoryFilter
		if m.HistorySearching {
			right += th.Text.Cursor.Render(" ")
		}
	}
	// The History view has no status line: its messages show here.
	switch {
	case m.RunError != "":
		right = th.ErrorMessage(m.RunError)
	case m.Notice != "" && !filtering && !m.HistorySearching:
		right = th.Message(theme.ToneInfo, m.Notice)
	}
	return th.Between(left, right+theme.Gap(theme.Space1), width)
}

func historyTabLabel(label string, visible, total int, filtering bool) string {
	if filtering {
		return fmt.Sprintf("%s %d/%d", label, visible, total)
	}
	return fmt.Sprintf("%s %d", label, total)
}

// historyCommandDetailRows describes the current command of the Commands
// tab: the command itself and its latest runs in this project.
func (m Model) historyCommandDetailRows(width, height int) []string {
	th := m.th
	commands := m.filteredHistoryCommands()
	if len(commands) == 0 {
		return th.EmptyState("No command selected.")
	}
	command := commands[clampHistoryIndex(m.HistoryCommandPos, len(commands))]
	rows := []string{""}
	for _, line := range wrapHistoryText(command, width) {
		rows = append(rows, th.Text.Key.Render(line))
	}
	count, _, _ := m.commandRunStats(command)
	rows = append(rows, "", th.Text.TitleRest.Render("Recent runs")+theme.Gap(theme.Space2)+th.Text.Subtle.Render(runCountLabel(count)+" in this project"))
	if count == 0 {
		rows = append(rows, th.Text.Muted.Render("Not run in this project yet."))
	}
	const whenWidth, targetsWidth = 6, 13
	for _, run := range m.RunHistory {
		if run.Command != command {
			continue
		}
		if len(rows) >= height-2 {
			break
		}
		left := th.Text.Subtle.Render(theme.PadRight(formatHistoryTime(run.Time), whenWidth)) + theme.Gap(theme.Space1) + m.historyResultLabel(run)
		rows = append(rows, th.Between(left, th.Text.Muted.Render(theme.PadLeft(fmt.Sprintf("%d/%d targets", run.Succeeded, run.Total), targetsWidth)), width))
	}
	rows = append(rows, "", th.Keycap("enter")+theme.Gap(theme.Space1)+th.Text.Subtle.Render("puts this command back in Run"))
	return truncateHistoryRows(rows, height)
}

var historyRunColumns = []theme.Column{
	{Title: "WHEN", Width: 6},
	{Title: "RESULT", Width: 15},
	{Title: "TARGETS", Width: 7, Right: true},
	{Title: "COMMAND"},
}

func (m Model) historyRunListRows(width, height int) []string {
	if height <= 0 {
		return nil
	}
	runs := m.filteredHistoryRuns()
	rows := []string{m.th.TableHeader(historyRunColumns, width)}
	if len(runs) == 0 {
		message := "No project runs yet."
		if len(m.RunHistory) > 0 {
			message = "No project runs match."
		}
		return append(rows, m.th.EmptyState(message)...)
	}
	position := clampHistoryIndex(m.HistoryPos, len(runs))
	visible := max(1, height-1)
	start := historyWindowStart(position, visible, len(runs))
	end := min(len(runs), start+visible)
	for i := start; i < end; i++ {
		run := runs[i]
		cells := []string{
			formatHistoryTime(run.Time),
			m.historyResultLabel(run),
			fmt.Sprintf("%d/%d", run.Succeeded, run.Total),
			m.highlightHistoryMatch(run.Command),
		}
		rows = append(rows, m.th.TableRow(historyRunColumns, cells, width, rowState(i == position)))
	}
	return rows
}

// rowState is the list state of a row: selected when it is the current one.
func rowState(current bool) theme.State {
	if current {
		return theme.StateSelected
	}
	return theme.StateNormal
}

var historyCommandColumns = []theme.Column{
	{Title: "#", Width: 3},
	{Title: "COMMAND"},
}

func (m Model) historyCommandListRows(width, height int) []string {
	if height <= 0 {
		return nil
	}
	commands := m.filteredHistoryCommands()
	rows := []string{m.th.TableHeader(historyCommandColumns, width)}
	if len(commands) == 0 {
		message := "No command history yet."
		if len(m.History) > 0 {
			message = "No commands match."
		}
		return append(rows, m.th.EmptyState(message)...)
	}
	position := clampHistoryIndex(m.HistoryCommandPos, len(commands))
	visible := max(1, height-1)
	start := historyWindowStart(position, visible, len(commands))
	end := min(len(commands), start+visible)
	for i := start; i < end; i++ {
		cells := []string{fmt.Sprintf("%d", i+1), m.highlightHistoryMatch(commands[i])}
		rows = append(rows, m.th.TableRow(historyCommandColumns, cells, width, rowState(i == position)))
	}
	return rows
}

func (m Model) historyDiagnosticRows(width, height int) []string {
	rows := m.historyDiagnosticAllRows(width, height)
	if len(rows) <= height {
		return rows
	}
	maxStart := len(rows) - height
	offsetFromEnd := min(max(0, m.HistoryDetailOffset), maxStart)
	start := maxStart - offsetFromEnd
	return rows[start : start+height]
}

// historyFieldWidth aligns the labels of the diagnostic details.
const historyFieldWidth = 8

var historyTargetColumns = []theme.Column{
	{Title: "STATUS", Width: 11},
	{Title: "EXIT", Width: 4, Right: true},
	{Title: "DURATION", Width: 8, Right: true},
	{Title: "TARGET"},
}

func (m Model) historyDiagnosticAllRows(width, height int) []string {
	if height <= 0 {
		return nil
	}
	run, ok := m.selectedHistoryRun()
	if !ok {
		return m.th.EmptyState("No project run selected.")
	}
	rows := []string{""}
	commandIndent := historyFieldWidth + theme.Space1
	commandRows := wrapHistoryText(run.Command, max(1, width-commandIndent))
	if len(commandRows) == 0 {
		commandRows = []string{m.th.Sym.Dash}
	}
	rows = append(rows, m.th.Field("command", commandRows[0], historyFieldWidth))
	for _, line := range commandRows[1:] {
		rows = append(rows, theme.Gap(commandIndent)+line)
	}
	completed := run.Time
	if !run.Ended.IsZero() {
		completed = run.Ended
	}
	rows = append(rows,
		m.th.Field("ended", formatHistoryExactTime(completed), historyFieldWidth),
		m.th.Field("duration", formatHistoryDuration(run.Started, run.Ended), historyFieldWidth),
		strings.Join([]string{
			m.historyResultLabel(run),
			fmt.Sprintf("%d ok", run.Succeeded),
			fmt.Sprintf("%d failed", run.Failed),
			fmt.Sprintf("%d cancelled", run.Cancelled),
		}, theme.Gap(theme.Space2)),
	)
	logs := "unavailable"
	if run.LogID != "" {
		logs = "retained"
	}
	rows = append(rows, m.th.Field("logs", logs, historyFieldWidth))
	if len(run.Targets) == 0 {
		rows = append(rows, "", m.th.Text.Muted.Render("target details unavailable for legacy run"))
		return rows
	}
	label := "Failed and cancelled targets"
	if m.HistoryShowAll {
		label = "All targets"
	}
	visibleTargets := m.visibleHistoryTargets()
	rows = append(rows, "", m.th.Section(fmt.Sprintf("%s (%d/%d)", label, len(visibleTargets), len(run.Targets))))
	if len(visibleTargets) == 0 {
		rows = append(rows, m.th.Text.Muted.Render("No failed or cancelled targets. Press a to show all."))
		return rows
	}
	if historyHasChanges(run.Targets) {
		return m.appendHistoryChanges(rows, visibleTargets, width, height)
	}
	rows = append(rows, m.th.TableHeader(historyTargetColumns, width))
	return m.appendHistoryTargetTableRows(rows, visibleTargets, width, height)
}

func (m Model) appendHistoryTargetTableRows(rows []string, targets []history.TargetEntry, width, height int) []string {
	selectedTarget, _ := m.selectedHistoryTarget()
	errorRows := 0
	if selectedTarget.Error != "" {
		errorRows = 1
	}
	remaining := max(1, height-len(rows)-errorRows)
	position := clampHistoryIndex(m.HistoryTargetPos, len(targets))
	start := historyWindowStart(position, remaining, len(targets))
	end := min(len(targets), start+remaining)
	for i := start; i < end; i++ {
		target := targets[i]
		exit := m.th.Sym.Dash
		if target.Status == core.StatusSucceeded || target.Status == core.StatusFailed {
			exit = fmt.Sprintf("%d", target.ExitCode)
		}
		cells := []string{
			m.historyTargetStatus(target.Status),
			exit,
			formatHistoryDuration(target.Started, target.Ended),
			target.RelPath,
		}
		rows = append(rows, m.th.TableRow(historyTargetColumns, cells, width, rowState(i == position)))
	}
	if selectedTarget.Error != "" {
		rows = append(rows, m.th.ErrorMessage(m.th.Truncate(selectedTarget.Error, max(1, width-theme.Space2))))
	}
	return rows
}

func (m Model) historyLogRows(width, height int) []string {
	target, ok := m.selectedHistoryTarget()
	if !ok {
		return m.th.EmptyState("No target selected.")
	}
	_ = target
	rows := []string{}
	switch {
	case m.HistoryLogLoading:
		rows = append(rows, m.th.Text.Muted.Render(m.th.Spinner(m.spinnerFrame)+" Loading persisted logs"))
	case m.HistoryLogError != "":
		rows = append(rows, m.th.ErrorMessage(m.HistoryLogError))
	case m.HistoryLog == "":
		rows = append(rows, m.th.Placeholder("(empty log)"))
	default:
		rows = append(rows, viewportRows(m.configuredHistoryLogViewport(width, max(1, height)))...)
	}
	return truncateHistoryRows(rows, height)
}

func (m Model) maxHistoryLogOffset() int {
	if m.HistoryLog == "" {
		return 0
	}
	width, height := m.historyLogViewportDimensions()
	model := m.configuredHistoryLogViewport(width, height)
	model.GotoBottom()
	return model.YOffset()
}

func (m Model) maxHistoryDetailOffset() int {
	layout := m.historyLayout(m.windowSize())
	width := max(1, layout.detailWidth-theme.PanelChromeWidth)
	return max(0, len(m.historyDiagnosticAllRows(width, layout.rows()))-layout.rows())
}

func (m Model) filteredHistoryRuns() []history.RunEntry {
	runs := make([]history.RunEntry, 0, len(m.RunHistory))
	for _, run := range m.RunHistory {
		if m.HistoryFilter == "" || filterMatches(run.Command, m.HistoryFilter) {
			runs = append(runs, run)
		}
	}
	return runs
}

func (m Model) filteredHistoryCommands() []string {
	commands := make([]string, 0, len(m.History))
	for _, command := range m.History {
		if m.HistoryFilter == "" || filterMatches(command, m.HistoryFilter) {
			commands = append(commands, command)
		}
	}
	return commands
}

func (m Model) selectedHistoryRun() (history.RunEntry, bool) {
	runs := m.filteredHistoryRuns()
	if len(runs) == 0 {
		return history.RunEntry{}, false
	}
	return runs[clampHistoryIndex(m.HistoryPos, len(runs))], true
}

func (m Model) visibleHistoryTargets() []history.TargetEntry {
	run, ok := m.selectedHistoryRun()
	if !ok {
		return nil
	}
	targets := make([]history.TargetEntry, 0, len(run.Targets))
	for _, target := range run.Targets {
		if !m.HistoryShowAll && target.Status != core.StatusFailed && target.Status != core.StatusCancelled {
			continue
		}
		targets = append(targets, target)
	}
	return targets
}

func (m Model) selectedHistoryTarget() (history.TargetEntry, bool) {
	targets := m.visibleHistoryTargets()
	if len(targets) == 0 {
		return history.TargetEntry{}, false
	}
	return targets[clampHistoryIndex(m.HistoryTargetPos, len(targets))], true
}

func (m Model) historyResultLabel(run history.RunEntry) string {
	switch {
	case run.Failed > 0:
		return m.renderStatus(core.StatusFailed, fmt.Sprintf("%d failed", run.Failed))
	case run.Cancelled > 0:
		return m.renderStatus(core.StatusCancelled, fmt.Sprintf("%d cancelled", run.Cancelled))
	case run.Total > 0 && run.Succeeded == run.Total:
		return m.renderStatus(core.StatusSucceeded, "ok")
	case run.Succeeded > 0:
		return m.renderStatus(core.StatusSucceeded, "partial")
	default:
		return m.th.Text.Subtle.Render("unknown")
	}
}

func (m Model) historyTargetStatus(status core.Status) string {
	return m.renderStatus(status, m.statusView(status).label)
}

func historyWindowStart(position, visible, total int) int {
	if visible <= 0 || total <= visible {
		return 0
	}
	return min(max(0, position-visible+1), total-visible)
}

func clampHistoryIndex(position, total int) int {
	if total <= 0 {
		return 0
	}
	return min(max(0, position), total-1)
}

func truncateHistoryRows(rows []string, height int) []string {
	if height <= 0 {
		return nil
	}
	if len(rows) <= height {
		return rows
	}
	return rows[:height]
}

func wrapHistoryText(value string, width int) []string {
	width = max(1, width)
	if value == "" {
		return nil
	}
	rows := []string{}
	var row strings.Builder
	rowWidth := 0
	for _, r := range value {
		cellWidth := ansi.StringWidth(string(r))
		if rowWidth > 0 && rowWidth+cellWidth > width {
			rows = append(rows, row.String())
			row.Reset()
			rowWidth = 0
		}
		row.WriteRune(r)
		rowWidth += cellWidth
	}
	if row.Len() > 0 {
		rows = append(rows, row.String())
	}
	return rows
}

func formatHistoryExactTime(value time.Time) string {
	if value.IsZero() {
		return "-"
	}
	return value.Local().Format("2006-01-02 15:04:05")
}

func formatHistoryDuration(started, ended time.Time) string {
	return formatExecutionDuration(started, ended)
}

func formatExecutionDuration(started, ended time.Time) string {
	if started.IsZero() || ended.IsZero() || ended.Before(started) {
		return "-"
	}
	duration := ended.Sub(started)
	if duration < time.Second {
		return duration.Round(time.Millisecond).String()
	}
	return duration.Round(time.Second).String()
}
