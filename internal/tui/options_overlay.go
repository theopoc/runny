package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/theopoc/runny/internal/core"
	"github.com/theopoc/runny/internal/tui/theme"
)

type sessionOption int

type sessionOptionCategory struct {
	name    string
	options []sessionOption
}

const (
	optionSerial sessionOption = iota
	optionWorkers
	optionFailFast
	optionCaptureOutput
	optionSaveLogs
	optionFollowOutput
	optionMaximize
)

var sessionOptions = []sessionOption{
	optionSerial,
	optionWorkers,
	optionFailFast,
	optionCaptureOutput,
	optionSaveLogs,
	optionFollowOutput,
	optionMaximize,
}

var sessionOptionCategories = []sessionOptionCategory{
	{name: "Execution", options: []sessionOption{optionSerial, optionWorkers, optionFailFast}},
	{name: "Logging", options: []sessionOption{optionCaptureOutput, optionSaveLogs}},
	{name: "Display", options: []sessionOption{optionFollowOutput, optionMaximize}},
}

func (m Model) handleOptionsKey(keyName string) (tea.Model, tea.Cmd) {
	m.normalizeOptionsSelection()
	selected := m.selectedSessionOption()
	switch keyName {
	case "esc", "q", "O", "1":
		m.showRunView()
	case "2", "H":
		m.showHistoryView()
	case "up", "k":
		m.moveOptionsSelection(-1)
	case "down", "j":
		m.moveOptionsSelection(1)
	case "right", "l", "+", "=":
		if selected == optionWorkers {
			m.adjustWorkers(1)
		}
	case "left", "h", "-":
		if selected == optionWorkers {
			m.adjustWorkers(-1)
		}
	case "a":
		if selected == optionWorkers {
			m.setWorkersAuto()
		}
	case " ", "space", "enter":
		m.toggleSessionOption(selected)
	}
	return m, nil
}

func (m Model) selectedSessionOption() sessionOption {
	m.normalizeOptionsSelection()
	return sessionOptions[m.OptionsPos]
}

func (m *Model) normalizeOptionsSelection() {
	m.OptionsPos = min(max(0, m.OptionsPos), len(sessionOptions)-1)
}

func (m *Model) moveOptionsSelection(delta int) {
	m.OptionsPos += delta
	m.normalizeOptionsSelection()
}

func (m *Model) toggleSessionOption(option sessionOption) {
	if option <= optionSaveLogs && m.hasActiveRuns() {
		m.Notice = "execution options locked while runs are active"
		return
	}
	switch option {
	case optionSerial:
		if m.mode() == core.ModeSerial {
			m.Mode = core.ModeParallel
		} else {
			m.Mode = core.ModeSerial
			m.Workers = 0
		}
	case optionWorkers:
		m.adjustWorkers(1)
		return
	case optionFailFast:
		m.FailFast = !m.FailFast
	case optionCaptureOutput:
		m.DisableLogging = !m.DisableLogging
		if m.DisableLogging {
			m.SaveLogs = false
		}
	case optionSaveLogs:
		if m.DisableLogging {
			m.Notice = "save logs requires capture output"
			return
		}
		m.SaveLogs = !m.SaveLogs
	case optionFollowOutput:
		m.LogFollow = !m.LogFollow
	case optionMaximize:
		m.Zoom = !m.Zoom
	}
	m.Notice = m.sessionOptionLabel(option) + " " + ternary(m.sessionOptionEnabled(option), "enabled", "disabled")
}

func (m *Model) adjustWorkers(delta int) {
	if m.sessionOptionLocked(optionWorkers) {
		m.Notice = "execution options locked while runs are active"
		return
	}
	if delta > 0 {
		m.Workers++
	} else if m.Workers <= 1 {
		m.Workers = 0
	} else {
		m.Workers--
	}
	m.Mode = core.ModeParallel
	m.Notice = "workers set to " + m.sessionWorkersLabel()
}

func (m *Model) setWorkersAuto() {
	if m.sessionOptionLocked(optionWorkers) {
		m.Notice = "execution options locked while runs are active"
		return
	}
	m.Workers = 0
	m.Mode = core.ModeParallel
	m.Notice = "workers set to auto"
}

// Options view layout.
const (
	// optionsSplitWidth is the width from which the details sit in their own
	// card beside the settings.
	optionsSplitWidth = 80
	optionsListShare  = 56
	optionFieldWidth  = 8
)

// renderOptionsView renders the Options view above the footer: every setting
// of the session, grouped, with the details of the current one.
func (m Model) renderOptionsView(width, height int) []string {
	m.normalizeOptionsSelection()
	th := m.th
	lines := []string{m.renderHeader(width)}
	if m.spacious(height) {
		lines = append(lines, theme.Gap(width))
	}
	bodyHeight := m.viewBodyHeight(height)
	current := sessionOptions[m.OptionsPos]
	listWidth := width
	split := width >= optionsSplitWidth
	if split {
		listWidth = (width - theme.Space2) * optionsListShare / 100
	}
	contentWidth := listWidth - theme.PanelChromeWidth
	rows := []string{""}
	for i, category := range sessionOptionCategories {
		if i > 0 {
			rows = append(rows, "")
		}
		rows = append(rows, th.Text.TitleRest.Render(category.name))
		for _, option := range category.options {
			rows = append(rows, m.renderSessionOptionRow(option, contentWidth))
		}
	}
	detail := m.renderSessionOptionDetail(current, max(1, width-listWidth-theme.Space2-theme.PanelChromeWidth))
	if !split {
		rows = append(rows, "")
		rows = append(rows, m.renderSessionOptionDetail(current, contentWidth)...)
	}
	list := th.Panel(theme.Panel{
		Title:  "Settings",
		Aside:  m.optionsMessage(),
		Rows:   rows,
		Width:  listWidth,
		Height: bodyHeight,
		State:  theme.StateFocus,
	})
	if !split {
		return append(lines, list...)
	}
	details := th.Panel(theme.Panel{
		Title:  m.sessionOptionLabel(current),
		Aside:  m.renderSessionOptionState(current),
		Rows:   append([]string{""}, detail...),
		Width:  width - listWidth - theme.Space2,
		Height: bodyHeight,
		Well:   true,
	})
	return append(lines, strings.Split(theme.Columns(list, details), "\n")...)
}

// optionsMessage is the right end of the settings card title: the latest
// message, since the Options view has no status line, or the scope of the
// settings.
func (m Model) optionsMessage() string {
	switch {
	case m.RunError != "":
		return m.th.ErrorMessage(m.RunError)
	case m.Notice != "":
		return m.th.Message(theme.ToneInfo, m.Notice)
	default:
		return m.th.Text.Subtle.Render("session only")
	}
}

// renderSessionOptionRow renders one setting: its label and its value, with
// the current one marked as the current row of the list.
func (m Model) renderSessionOptionRow(option sessionOption, width int) string {
	th := m.th
	current := int(option) == m.OptionsPos
	label := th.CursorPrefix(current) + theme.Indent(m.sessionOptionLabel(option))
	if m.sessionOptionLocked(option) && !current {
		label = th.Text.Subtle.Render(label)
	}
	state := m.renderSessionOptionState(option)
	if current {
		return th.SplitRow(label, max(1, width-theme.Width(state)), state)
	}
	return th.Between(label, state, width)
}

func (m Model) renderSessionOptionState(option sessionOption) string {
	th := m.th
	sym := th.Sym
	switch {
	case m.sessionOptionLocked(option):
		return th.Pill(theme.ToneSubtle, sym.Locked+" locked")
	case option == optionWorkers:
		return th.Pill(theme.ToneAccent, m.sessionWorkersLabel())
	case m.sessionOptionEnabled(option):
		return th.Pill(theme.ToneSuccess, sym.On+" on")
	default:
		return th.Pill(theme.ToneSubtle, sym.Off+" off")
	}
}

func (m Model) sessionWorkersLabel() string {
	if m.Workers > 0 {
		return fmt.Sprintf("%d", m.Workers)
	}
	return "auto"
}

// renderSessionOptionDetail explains a setting: what it does, how to change
// it, and why it is locked when it is.
func (m Model) renderSessionOptionDetail(option sessionOption, width int) []string {
	th := m.th
	rows := wrapWords(m.sessionOptionDescription(option), width)
	change := th.Keycap("space")
	if option == optionWorkers {
		change = th.Keycap("+") + theme.Gap(theme.Space1) + th.Keycap("-") + theme.Gap(theme.Space1) + th.Keycap("a") +
			theme.Gap(theme.Space1) + th.Text.Muted.Render("auto")
	}
	rows = append(rows, "",
		th.Field("scope", "this session", optionFieldWidth),
		th.Field("change", change, optionFieldWidth),
	)
	locked := ""
	switch {
	case option <= optionSaveLogs && m.hasActiveRuns():
		locked = "Locked until active runs finish or are cancelled."
	case option == optionSaveLogs && m.DisableLogging:
		locked = "Unavailable while Capture output is off."
	}
	if locked != "" {
		rows = append(rows, "")
		for _, line := range wrapWords(locked, width) {
			rows = append(rows, th.Text.Warning.Render(line))
		}
	}
	return rows
}

func (m Model) sessionOptionLocked(option sessionOption) bool {
	return option <= optionSaveLogs && m.hasActiveRuns() || option == optionSaveLogs && m.DisableLogging
}

func (m Model) sessionOptionEnabled(option sessionOption) bool {
	switch option {
	case optionSerial:
		return m.mode() == core.ModeSerial
	case optionWorkers:
		return m.mode() == core.ModeParallel
	case optionFailFast:
		return m.FailFast
	case optionCaptureOutput:
		return !m.DisableLogging
	case optionSaveLogs:
		return m.SaveLogs
	case optionFollowOutput:
		return m.LogFollow
	case optionMaximize:
		return m.Zoom
	default:
		return false
	}
}

func (m Model) sessionOptionLabel(option sessionOption) string {
	switch option {
	case optionSerial:
		return "Serial execution"
	case optionWorkers:
		return "Workers"
	case optionFailFast:
		return "Stop on first failure"
	case optionCaptureOutput:
		return "Capture output"
	case optionSaveLogs:
		return "Save logs"
	case optionFollowOutput:
		return "Follow output"
	case optionMaximize:
		return "Maximize pane"
	default:
		return "Option"
	}
}

func (m Model) sessionOptionDescription(option sessionOption) string {
	switch option {
	case optionSerial:
		return "Runs targets one by one. Workers becomes auto."
	case optionWorkers:
		return "Max parallel runs. +/- adjusts; a sets auto."
	case optionFailFast:
		return "Stops queued targets after first failure."
	case optionCaptureOutput:
		return "Keeps live output in memory for this session."
	case optionSaveLogs:
		return "Persists captured output after each run."
	case optionFollowOutput:
		return "Keeps output pinned to newest line."
	case optionMaximize:
		return "Shows one pane at a time. tab switches panes."
	default:
		return ""
	}
}
