package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/theopoc/runny/internal/core"
	"github.com/theopoc/runny/internal/history"
	runpkg "github.com/theopoc/runny/internal/run"
	"github.com/theopoc/runny/internal/tui/theme"
)

type Focus int

const (
	FocusCommand Focus = iota
	FocusTargets
	FocusFilter
	FocusLogs
)

type Options struct {
	Command            string
	Targets            []core.Target
	Mode               core.ExecutionMode
	Workers            int
	FailFast           bool
	SaveLogs           bool
	DisableLogging     bool
	LogRoot            string
	CommandHistoryPath string
	FilterHistoryPath  string
	RunHistoryPath     string
	// Theme is the resolved design system; nil selects theme.Default.
	Theme *theme.Theme
	// DetectBackground asks the terminal for its background color at startup
	// and switches between the light and dark palettes accordingly.
	DetectBackground bool
	startRun         startRunFunc
	lifecycleCtx     context.Context
	programOptions   []tea.ProgramOption
	clipboardCopy    clipboardCopyFunc
}

type activeRun interface {
	Next(context.Context) (runpkg.Event, error)
	Cancel(runpkg.CancelScope) runpkg.Cancellation
}

type startRunFunc func(context.Context, runpkg.Spec) (activeRun, error)

type Model struct {
	Command                string
	commandCursor          int
	commandCursorValid     bool
	commandSelection       int
	commandSelecting       bool
	filterCursor           int
	filterCursorValid      bool
	filterSelection        int
	filterSelecting        bool
	Targets                []core.Target
	Status                 map[string]core.Status
	Changes                map[string]core.ChangeSummary
	Logs                   map[string]string
	liveLogTruncated       map[string]bool
	TargetStarted          map[string]time.Time
	TargetEnded            map[string]time.Time
	RunStarted             time.Time
	RunEnded               time.Time
	History                []string
	RunHistory             []history.RunEntry
	Focus                  Focus
	Cursor                 int
	DirectoryOffset        int
	HistoryPos             int
	HistoryTab             historyTab
	HistoryDepth           historyDepth
	HistoryCommandPos      int
	HistoryTargetPos       int
	HistoryShowAll         bool
	HistoryLog             string
	HistoryLogError        string
	HistoryLogLoading      bool
	HistoryDetailOffset    int
	historyLogRunID        string
	historyLogTargetID     string
	CommandHistoryPos      int
	CommandDraft           string
	Filter                 string
	statusFilter           core.Status
	filterHistory          []string
	filterHistoryPos       int
	filterDraft            string
	filterHistoryWriter    *filterHistoryWriter
	filterHistoryRevision  uint64
	ShowHelp               bool
	ShowHistory            bool
	ShowCommand            bool
	ShowPalette            bool
	ShowOptions            bool
	OptionsTab             int
	OptionsPos             int
	ConfirmRun             bool
	confirmRunCommand      string
	confirmRunTargets      []core.Target
	ConfirmCancelSelected  bool
	confirmCancelTargetIDs []string
	ConfirmCancelAll       bool
	ConfirmQuit            bool
	ConfirmQuitYes         bool
	Zoom                   bool
	Palette                string
	PalettePos             int
	HistoryFilter          string
	HistorySearching       bool
	LogFollow              bool
	Running                bool
	spinnerFrame           int
	spinnerActive          bool
	RunError               string
	Notice                 string
	Width                  int
	Height                 int
	Mode                   core.ExecutionMode
	Workers                int
	FailFast               bool
	SaveLogs               bool
	DisableLogging         bool
	LogRoot                string
	CommandHistoryPath     string
	RunHistoryPath         string
	commandBeforeEdit      string
	commandReturnFocus     Focus
	activeRun              activeRun
	startLifecycle         startRunFunc
	lifecycleCtx           context.Context
	outputViewport         viewport.Model
	outputLayout           *logLayoutCache
	outputSelection        outputSelection
	copyToast              copyToast
	clipboardCopy          clipboardCopyFunc
	historyLogViewport     viewport.Model
	historyLogLayout       *logLayoutCache
	panelSplitWidth        int
	panelSplitBasis        int
	paneResizeActive       bool
	paneResizeGrabOffset   int
	paneResizeStartX       int
	paneResizeMoved        bool
	th                     *theme.Theme
	detectBackground       bool
	now                    func() time.Time
}

func NewModel(opts Options) Model {
	status := map[string]core.Status{}
	logs := map[string]string{}
	started := map[string]time.Time{}
	ended := map[string]time.Time{}
	for _, target := range opts.Targets {
		status[target.ID] = core.StatusIdle
		logs[target.ID] = ""
	}
	startRun := opts.startRun
	if startRun == nil {
		runtime := runpkg.NewLocal(runpkg.LocalOptions{
			CommandHistoryPath: opts.CommandHistoryPath,
			RunHistoryPath:     opts.RunHistoryPath,
			LogRoot:            opts.LogRoot,
		})
		startRun = func(ctx context.Context, spec runpkg.Spec) (activeRun, error) {
			return runtime.Start(ctx, spec)
		}
	}
	lifecycleCtx := opts.lifecycleCtx
	if lifecycleCtx == nil {
		lifecycleCtx = context.Background()
	}
	clipboardCopy := opts.clipboardCopy
	if clipboardCopy == nil {
		system := defaultClipboardRuntime()
		clipboardCopy = func(ctx context.Context, text string) tea.Msg {
			return copyToSystemClipboard(ctx, text, system)
		}
	}
	th := opts.Theme
	if th == nil {
		th = theme.Default()
	}
	model := Model{
		th:                 th,
		detectBackground:   opts.DetectBackground,
		Command:            opts.Command,
		Targets:            opts.Targets,
		Status:             status,
		Changes:            map[string]core.ChangeSummary{},
		Logs:               logs,
		liveLogTruncated:   map[string]bool{},
		TargetStarted:      started,
		TargetEnded:        ended,
		Focus:              FocusTargets,
		Mode:               opts.Mode,
		Workers:            opts.Workers,
		FailFast:           opts.FailFast,
		SaveLogs:           opts.SaveLogs,
		DisableLogging:     opts.DisableLogging,
		LogRoot:            opts.LogRoot,
		CommandHistoryPath: opts.CommandHistoryPath,
		RunHistoryPath:     opts.RunHistoryPath,
		CommandHistoryPos:  -1,
		filterHistoryPos:   -1,
		startLifecycle:     startRun,
		lifecycleCtx:       lifecycleCtx,
		LogFollow:          true,
		outputViewport:     newLogViewport(),
		outputLayout:       &logLayoutCache{},
		clipboardCopy:      clipboardCopy,
		historyLogViewport: newLogViewport(),
		historyLogLayout:   &logLayoutCache{},
		now:                time.Now,
	}
	if opts.CommandHistoryPath != "" {
		if entries, err := history.ReadCommands(opts.CommandHistoryPath); err == nil {
			for i := len(entries) - 1; i >= 0; i-- {
				model.History = append(model.History, entries[i].Command)
			}
		}
	}
	if opts.RunHistoryPath != "" {
		if entries, err := history.ReadRuns(opts.RunHistoryPath); err == nil {
			for i := len(entries) - 1; i >= 0; i-- {
				model.RunHistory = append(model.RunHistory, entries[i])
			}
		}
	}
	if opts.FilterHistoryPath != "" {
		model.filterHistoryWriter = &filterHistoryWriter{path: opts.FilterHistoryPath}
		entries, err := history.ReadFilters(opts.FilterHistoryPath)
		if err != nil {
			model.Notice = fmt.Sprintf("read filter history: %v", err)
		} else {
			seen := make(map[string]bool)
			for _, value := range entries {
				filter := parseTargetFilter(value)
				if seen[value] || filter.err != nil || !filter.active() {
					continue
				}
				model.filterHistory = append(model.filterHistory, value)
				seen[value] = true
				if len(model.filterHistory) == filterHistoryLimit {
					break
				}
			}
		}
	}
	return model
}

func (m Model) Init() tea.Cmd {
	if m.detectBackground {
		return tea.RequestBackgroundColor
	}
	return nil
}

// retheme rebuilds the design system after the terminal reported its
// background or color profile. A monochrome theme is never upgraded: it was
// chosen because of NO_COLOR or a terminal without color support.
func (m *Model) retheme(mode theme.Mode, profile colorprofile.Profile) {
	if !m.th.HasColor() {
		profile = m.th.Profile
	}
	if mode == m.th.Mode && profile == m.th.Profile {
		return
	}
	m.th = theme.New(theme.Options{Mode: mode, Profile: profile, ASCII: !m.th.Unicode})
}

type runEventMsg struct {
	event runpkg.Event
	err   error
}

type shutdownMsg struct{}

type historyLogLoadedMsg struct {
	runID    string
	targetID string
	content  string
	err      error
}

type paletteCommand struct {
	Name        string
	Description string
}

var paletteCommands = []paletteCommand{
	{Name: "run", Description: "run selected targets"},
	{Name: "command", Description: "edit command input"},
	{Name: "options", Description: "open session options"},
	{Name: "failed", Description: "select failed targets"},
	{Name: "rerun-failed", Description: "rerun failed targets with confirmation"},
	{Name: "cancel", Description: "cancel selected running or queued targets"},
	{Name: "cancel-all", Description: "cancel all active and queued work"},
	{Name: "workers N|auto", Description: "set max parallel target runs or auto"},
	{Name: "serial", Description: "switch to serial mode"},
	{Name: "parallel", Description: "switch to parallel mode"},
	{Name: "logs", Description: "focus output"},
	{Name: "history", Description: "open command and run history"},
	{Name: "clear-filter", Description: "clear current filter"},
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		if m.detectBackground {
			mode := theme.Light
			if msg.IsDark() {
				mode = theme.Dark
			}
			m.retheme(mode, m.th.Profile)
		}
		return m, nil
	case tea.ColorProfileMsg:
		m.retheme(m.th.Mode, msg.Profile)
		return m, nil
	}
	if saved, ok := msg.(filterHistorySavedMsg); ok {
		if saved.err != nil {
			m.Notice = saved.err.Error()
		}
		return m, nil
	}
	if result, ok := msg.(clipboardResultMsg); ok {
		return m, m.showCopyToast(result.status)
	}
	if osc, ok := msg.(clipboardOSCMsg); ok {
		timer := m.showCopyToast(clipboardSent)
		return m, tea.Batch(tea.SetClipboard(osc.text), timer)
	}
	if dismiss, ok := msg.(dismissCopyToastMsg); ok {
		if m.copyToast.generation == dismiss.generation {
			m.copyToast = copyToast{}
		}
		return m, nil
	}
	if paste, ok := msg.(tea.PasteMsg); ok {
		if m.Focus == FocusCommand && m.ShowCommand && !m.ShowHelp {
			m.insertCommandText(paste.Content)
			return m, nil
		}
		if m.Focus == FocusFilter && !m.ShowHelp {
			m.insertFilterText(paste.Content)
			return m, nil
		}
		return m, nil
	}
	if clipboard, ok := msg.(tea.ClipboardMsg); ok {
		if m.Focus == FocusCommand && m.ShowCommand && !m.ShowHelp {
			m.insertCommandText(clipboard.Content)
			return m, nil
		}
		if m.Focus == FocusFilter && !m.ShowHelp {
			m.insertFilterText(clipboard.Content)
			return m, nil
		}
		return m, nil
	}
	if _, ok := msg.(spinnerTickMsg); ok {
		if !m.spinning() {
			m.spinnerActive = false
			return m, nil
		}
		m.spinnerActive = true
		m.spinnerFrame = (m.spinnerFrame + 1) % theme.SpinnerCycle
		return m, spinnerTick()
	}
	if _, ok := msg.(shutdownMsg); ok {
		m.cancelAll()
		return m, tea.Quit
	}
	if loaded, ok := msg.(historyLogLoadedMsg); ok {
		m.applyHistoryLogLoaded(loaded)
		return m, nil
	}
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.Width = size.Width
		m.Height = size.Height
		if !m.canResizePanes() {
			m.paneResizeActive = false
			m.paneResizeMoved = false
		}
		m.ensureDirectoryOffset()
		m.syncOutputViewport()
		m.refreshOutputSelection()
		if m.ShowHistory && m.HistoryDepth == historyDepthLogs {
			m.syncHistoryLogViewport()
		}
		if m.ShowHistory && m.HistoryDepth == historyDepthTargets {
			m.HistoryDetailOffset = min(m.HistoryDetailOffset, m.maxHistoryDetailOffset())
		}
		return m, nil
	}
	if next, ok := msg.(runEventMsg); ok {
		return m.applyRunEvent(next)
	}
	if click, ok := msg.(tea.MouseClickMsg); ok {
		var saveFilter tea.Cmd
		if click.Button == tea.MouseLeft && click.Mod == 0 {
			m.paneResizeActive = false
			m.paneResizeMoved = false
			if m.startPaneResize(click.X, click.Y) {
				return m, nil
			}
			targetIndex, targetHit := m.directoryTargetAt(click.X, click.Y)
			if focus, hit := m.paneFocusAt(click.X, click.Y); hit {
				if focus == FocusLogs {
					m.Focus = focus
					m.startOutputSelection(click.X, click.Y)
					return m, nil
				}
				if m.Focus == FocusFilter && focus == FocusTargets {
					saveFilter = m.commitFilterHistory()
				}
				m.Focus = focus
				if targetHit {
					m.setCursor(targetIndex)
				}
			}
		}
		return m, saveFilter
	}
	if motion, ok := msg.(tea.MouseMotionMsg); ok {
		if m.paneResizeActive {
			if motion.Button == tea.MouseLeft {
				m.resizePanesAt(motion.X)
			}
			return m, nil
		}
		if motion.Button == tea.MouseLeft && motion.Mod == 0 {
			m.extendOutputSelection(motion.X, motion.Y)
		}
		return m, nil
	}
	if release, ok := msg.(tea.MouseReleaseMsg); ok {
		if m.paneResizeActive {
			if release.Button == tea.MouseLeft {
				m.resizePanesAt(release.X)
				m.paneResizeActive = false
				m.paneResizeMoved = false
			}
			return m, nil
		}
		if release.Button == tea.MouseLeft && release.Mod == 0 {
			m.extendOutputSelection(release.X, release.Y)
			m.finishOutputSelection()
		}
		return m, nil
	}
	if wheel, ok := msg.(tea.MouseWheelMsg); ok {
		m.handleMouseWheel(wheel)
		return m, nil
	}
	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	keyName := key.String()
	if key.Key().Mod&(tea.ModCtrl|tea.ModAlt|tea.ModSuper) != 0 {
		keyName = strings.ToLower(key.Keystroke())
	} else if key.Key().Text != "" {
		keyName = key.Key().Text
	}
	if matchesKey(keyName, defaultKeys.ConfirmQuit) && !((m.Focus == FocusCommand && m.hasCommandSelection()) || (m.Focus == FocusFilter && m.hasFilterSelection())) {
		m.ShowHelp = false
		m.ShowHistory = false
		m.ShowPalette = false
		m.ShowOptions = false
		m.ConfirmRun = false
		m.clearConfirmedRun()
		m.ConfirmCancelSelected = false
		m.confirmCancelTargetIDs = nil
		m.ConfirmCancelAll = false
		m.ConfirmQuit = true
		m.ConfirmQuitYes = true
		return m, nil
	}
	if matchesKey(keyName, defaultKeys.Help) {
		m.ShowHelp = !m.ShowHelp
		return m, nil
	}
	if m.ShowHelp || m.ShowHistory || m.ShowOptions || m.ConfirmRun || m.ConfirmCancelSelected || m.ConfirmCancelAll || m.ConfirmQuit {
		return m.handleOverlayKey(keyName, key)
	}
	if m.ShowPalette {
		return m.handlePaletteKey(keyName, key)
	}
	if m.Focus == FocusCommand {
		return m.handleCommandKey(keyName, key)
	}
	if m.Focus == FocusFilter {
		return m.handleFilterKey(keyName, key)
	}
	if m.Focus == FocusTargets {
		if updated, cmd, handled := m.handleTargetKey(keyName); handled {
			return updated, cmd
		}
	}
	switch {
	case matchesKey(keyName, defaultKeys.Escape):
		if m.outputSelection.active() {
			m.clearOutputSelection()
			if m.Focus != FocusTargets {
				return m, nil
			}
		}
		if m.Filter != "" || m.statusFilter != "" {
			m.clearTargetFilters()
		}
		return m, nil
	case matchesKey(keyName, defaultKeys.Quit):
		m.ConfirmQuit = true
		m.ConfirmQuitYes = true
		return m, nil
	case matchesKey(keyName, defaultKeys.Command):
		m.openCommandOverlay()
	case matchesKey(keyName, defaultKeys.Palette):
		m.ShowPalette = true
		m.Palette = ""
		m.PalettePos = 0
	case matchesKey(keyName, defaultKeys.Options):
		m.ShowOptions = true
		m.normalizeOptionsSelection()
	case matchesKey(keyName, defaultKeys.NextPane):
		m.cycleFocus(1)
	case matchesKey(keyName, defaultKeys.PreviousPane):
		m.cycleFocus(-1)
	case matchesKey(keyName, defaultKeys.Filter):
		m.openFilterEditor()
	case matchesKey(keyName, defaultKeys.History):
		if m.ShowHistory {
			m.ShowHistory = false
		} else {
			m.openHistory()
		}
	case matchesKey(keyName, defaultKeys.Zoom):
		m.Zoom = !m.Zoom
		if m.Zoom {
			m.Notice = "zoom enabled"
		} else {
			m.Notice = "split view enabled"
		}
	case matchesKey(keyName, defaultKeys.PageUp):
		m.scrollPreview(-5)
	case matchesKey(keyName, defaultKeys.PageDown):
		m.scrollPreview(5)
	case matchesKey(keyName, defaultKeys.HalfPageUp):
		m.scrollPreview(-3)
	case matchesKey(keyName, defaultKeys.HalfPageDown):
		m.scrollPreview(3)
	case matchesKey(keyName, defaultKeys.Follow):
		m.LogFollow = !m.LogFollow
	case matchesKey(keyName, defaultKeys.Copy):
		if m.Focus == FocusLogs {
			return m.copyCurrentOutput()
		}
	}
	return m, nil
}

func (m Model) handleTargetKey(keyName string) (tea.Model, tea.Cmd, bool) {
	switch {
	case matchesKey(keyName, defaultKeys.Run):
		updated, cmd := m.startRun(false)
		return updated, cmd, true
	case matchesKey(keyName, defaultKeys.Up):
		m.moveCursor(-1)
	case matchesKey(keyName, defaultKeys.Down):
		m.moveCursor(1)
	case matchesKey(keyName, defaultKeys.NextMatch):
		if m.hasActiveTargetFilter() {
			m.moveFilterMatch(1)
		}
	case matchesKey(keyName, defaultKeys.PreviousMatch):
		if m.hasActiveTargetFilter() {
			m.moveFilterMatch(-1)
		}
	case matchesKey(keyName, defaultKeys.First):
		m.moveCursorToEdge(false)
	case matchesKey(keyName, defaultKeys.Last):
		m.moveCursorToEdge(true)
	case matchesKey(keyName, defaultKeys.ToggleTarget):
		m.toggleFocused()
	case matchesKey(keyName, defaultKeys.ToggleAll):
		m.toggleAllSelected()
	case matchesKey(keyName, defaultKeys.Unfold):
		m.setFolded(false)
	case matchesKey(keyName, defaultKeys.Fold):
		m.setFolded(true)
	case matchesKey(keyName, defaultKeys.Cancel):
		m.cancelSelectedOrFocused()
	case matchesKey(keyName, defaultKeys.FilterFailed):
		m.toggleStatusFilter(core.StatusFailed)
	case matchesKey(keyName, defaultKeys.FilterRunning):
		m.toggleStatusFilter(core.StatusRunning)
	case matchesKey(keyName, defaultKeys.FilterOK):
		m.toggleStatusFilter(core.StatusSucceeded)
	case matchesKey(keyName, defaultKeys.RerunFailed):
		if !m.hasActiveRuns() && m.failedCount() > 0 {
			m.ConfirmRun = true
		} else if m.hasActiveRuns() {
			m.Notice = "finish or cancel active run before rerun failed"
		} else {
			m.Notice = "no failed targets to rerun"
		}
	default:
		return m, nil, false
	}
	return m, nil, true
}

func (m *Model) handleMouseWheel(wheel tea.MouseWheelMsg) {
	if m.ShowHelp || m.ShowHistory || m.ShowOptions || m.ShowPalette || m.ConfirmRun || m.ConfirmCancelSelected || m.ConfirmCancelAll || m.ConfirmQuit {
		return
	}

	direction := 0
	switch wheel.Button {
	case tea.MouseWheelUp:
		direction = -1
	case tea.MouseWheelDown:
		direction = 1
	default:
		return
	}

	switch m.Focus {
	case FocusTargets:
		m.moveCursor(direction)
	case FocusLogs:
		if m.outputSelection.active() {
			m.scrollOutputSelection(direction * 3)
			return
		}
		m.syncOutputViewport()
		if m.LogFollow {
			m.outputViewport.GotoBottom()
		}
		m.scrollPreparedOutput(direction * 3)
	}
}

func (m Model) handleCommandKey(keyName string, key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyName {
	case "enter":
		if strings.TrimSpace(m.Command) == "" {
			m.RunError = "command is empty"
			m.Notice = ""
			return m, nil
		}
		if m.Running {
			m.Notice = "run already in progress"
			return m, nil
		}
		m.ShowCommand = false
		m.Focus = m.commandReturnFocus
		m.commandBeforeEdit = ""
		return m.startRun(false)
	case "esc":
		m.cancelCommandOverlay()
	case "tab":
		m.cycleFocus(1)
	case "shift+tab":
		m.cycleFocus(-1)
	case "up":
		m.previousCommandHistory()
	case "down":
		m.nextCommandHistory()
	case "left":
		m.moveCommandCursor(-1, false)
	case "right":
		m.moveCommandCursor(1, false)
	case "shift+left":
		m.moveCommandCursor(-1, true)
	case "shift+right":
		m.moveCommandCursor(1, true)
	case "alt+left", "alt+b":
		m.moveCommandCursorByWord(-1, false)
	case "alt+right", "alt+f":
		m.moveCommandCursorByWord(1, false)
	case "alt+shift+left", "alt+shift+b":
		m.moveCommandCursorByWord(-1, true)
	case "alt+shift+right", "alt+shift+f":
		m.moveCommandCursorByWord(1, true)
	case "home", "ctrl+a":
		m.setCommandCursor(0, false)
	case "end", "ctrl+e":
		m.setCommandCursor(len(splitGraphemes(m.Command)), false)
	case "shift+home":
		m.setCommandCursor(0, true)
	case "shift+end":
		m.setCommandCursor(len(splitGraphemes(m.Command)), true)
	case "backspace":
		m.deleteCommandBackward()
	case "delete":
		m.deleteCommandForward()
	case "ctrl+u":
		m.commandLineEditor().clear()
		m.Notice = "command cleared"
		m.RunError = ""
		m.resetCommandHistoryNavigation()
	case "ctrl+w":
		m.deleteCommandWordBackward()
	case "ctrl+c", "super+c":
		return m, tea.SetClipboard(m.selectedCommandText())
	case "ctrl+x", "super+x":
		selected := m.selectedCommandText()
		if selected != "" {
			m.deleteCommandSelection()
			m.resetCommandHistoryNavigation()
			return m, tea.SetClipboard(selected)
		}
	case "ctrl+v", "super+v":
		return m, func() tea.Msg { return tea.ReadClipboard() }
	case " ", "space":
		m.insertCommandText(" ")
	default:
		if key.Key().Text != "" {
			m.insertCommandText(key.Key().Text)
		}
	}
	return m, nil
}

func (m *Model) openCommandOverlay() {
	if m.ShowCommand {
		return
	}
	m.commandBeforeEdit = m.Command
	m.commandReturnFocus = m.Focus
	if m.commandReturnFocus == FocusCommand || m.commandReturnFocus == FocusFilter {
		m.commandReturnFocus = FocusTargets
	}
	m.ShowCommand = true
	m.Focus = FocusCommand
	m.moveCommandCursorToEnd()
	m.resetCommandHistoryNavigation()
	m.RunError = ""
	m.Notice = ""
}

func (m *Model) cancelCommandOverlay() {
	m.Command = m.commandBeforeEdit
	m.commandBeforeEdit = ""
	m.ShowCommand = false
	m.Focus = m.commandReturnFocus
	m.moveCommandCursorToEnd()
	m.resetCommandHistoryNavigation()
	m.RunError = ""
	m.Notice = ""
}

func (m Model) handleFilterKey(keyName string, key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	var saveFilter tea.Cmd
	switch keyName {
	case "esc":
		m.Focus = FocusTargets
		if m.Filter != "" || m.statusFilter != "" {
			m.clearTargetFilters()
		} else {
			m.resetFilterHistoryNavigation()
			m.RunError = ""
		}
	case "enter":
		filter := parseTargetFilter(m.Filter)
		if filter.err != nil {
			m.syncTargetFilterError()
			return m, nil
		}
		if !filter.active() {
			m.filterLineEditor().clear()
		} else {
			saveFilter = m.commitFilterHistory()
		}
		m.clearTargetFilterError()
		m.Focus = FocusTargets
	case "ctrl+u":
		m.clearFilterInput()
	case "tab":
		saveFilter = m.commitFilterHistory()
		m.cycleFocus(1)
	case "shift+tab":
		saveFilter = m.commitFilterHistory()
		m.cycleFocus(-1)
	case "up":
		m.previousFilterHistory()
	case "down":
		m.nextFilterHistory()
	case "left":
		m.moveFilterCursor(-1, false)
	case "right":
		m.moveFilterCursor(1, false)
	case "shift+left":
		m.moveFilterCursor(-1, true)
	case "shift+right":
		m.moveFilterCursor(1, true)
	case "alt+left", "alt+b":
		m.moveFilterCursorByWord(-1, false)
	case "alt+right", "alt+f":
		m.moveFilterCursorByWord(1, false)
	case "alt+shift+left", "alt+shift+b":
		m.moveFilterCursorByWord(-1, true)
	case "alt+shift+right", "alt+shift+f":
		m.moveFilterCursorByWord(1, true)
	case "home", "ctrl+a":
		m.setFilterCursor(0, false)
	case "end", "ctrl+e":
		m.setFilterCursor(len(splitGraphemes(m.Filter)), false)
	case "shift+home":
		m.setFilterCursor(0, true)
	case "shift+end":
		m.setFilterCursor(len(splitGraphemes(m.Filter)), true)
	case "backspace":
		m.deleteFilterBackward()
	case "delete":
		m.deleteFilterForward()
	case "ctrl+w":
		m.deleteFilterWordBackward()
	case "ctrl+c", "super+c":
		return m, tea.SetClipboard(m.selectedFilterText())
	case "ctrl+x", "super+x":
		selected := m.selectedFilterText()
		if selected != "" {
			m.deleteFilterSelection()
			return m, tea.SetClipboard(selected)
		}
	case "ctrl+v", "super+v":
		return m, func() tea.Msg { return tea.ReadClipboard() }
	case " ", "space":
		m.insertFilterText(" ")
	default:
		if key.Key().Text != "" {
			m.insertFilterText(key.Key().Text)
		}
	}
	return m, saveFilter
}

func (m Model) handlePaletteKey(keyName string, key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyName {
	case "esc":
		m.ShowPalette = false
	case "ctrl+u":
		m.Palette = ""
		m.PalettePos = 0
		m.RunError = ""
	case "backspace":
		if m.Palette != "" {
			m.Palette = deleteLastRune(m.Palette)
			m.PalettePos = 0
			m.RunError = ""
		}
	case "up":
		if m.PalettePos > 0 {
			m.PalettePos--
		}
	case "down":
		if m.PalettePos < len(m.filteredPaletteCommands())-1 {
			m.PalettePos++
		}
	case "enter":
		command := strings.TrimSpace(m.Palette)
		matches := m.filteredPaletteCommands()
		if len(matches) == 0 && !m.paletteInputIsRunnable(command) {
			m.RunError = "no palette command matches"
			m.Notice = ""
			return m, nil
		}
		if len(matches) > 0 && (command == "" || !m.paletteInputIsRunnable(command)) {
			command = matches[m.PalettePos].Name
		}
		m.ShowPalette = false
		return m.executePaletteCommand(command)
	default:
		if key.Key().Text != "" {
			m.Palette += key.Key().Text
			m.PalettePos = 0
			m.RunError = ""
		}
	}
	return m, nil
}

func (m Model) paletteInputIsRunnable(command string) bool {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return false
	}
	if fields[0] == "workers" {
		return len(fields) == 2
	}
	for _, candidate := range paletteCommands {
		if fields[0] == candidate.Name {
			return true
		}
	}
	return false
}

func (m Model) filteredPaletteCommands() []paletteCommand {
	query := strings.TrimSpace(m.Palette)
	if query == "" {
		return paletteCommands
	}
	matches := make([]paletteCommand, 0, len(paletteCommands))
	for _, command := range paletteCommands {
		if filterMatches(command.Name, query) || filterMatches(command.Description, query) {
			matches = append(matches, command)
		}
	}
	return matches
}

func (m Model) executePaletteCommand(command string) (tea.Model, tea.Cmd) {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return m, nil
	}
	switch fields[0] {
	case "run":
		return m.startRun(false)
	case "failed":
		m.selectFailedTargets()
	case "command":
		m.openCommandOverlay()
	case "options":
		m.ShowOptions = true
		m.OptionsTab = 0
		m.OptionsPos = 0
	case "rerun-failed":
		if !m.hasActiveRuns() && m.failedCount() > 0 {
			m.ConfirmRun = true
		}
	case "cancel":
		m.cancelSelectedOrFocused()
	case "cancel-all":
		if m.hasActiveRuns() {
			m.ConfirmCancelAll = true
		} else {
			m.cancelAll()
		}
	case "workers":
		if len(fields) != 2 || fields[1] == "N" || fields[1] == "N|auto" {
			m.RunError = "usage: workers N|auto"
			m.Notice = ""
			return m, nil
		}
		if strings.EqualFold(fields[1], "auto") {
			m.Workers = 0
			m.Mode = core.ModeParallel
			m.RunError = ""
			m.Notice = "workers set to auto"
			return m, nil
		}
		workers, err := strconv.Atoi(fields[1])
		if err != nil || workers < 1 {
			m.RunError = "workers must be >= 1 or auto"
			m.Notice = ""
			return m, nil
		}
		m.Workers = workers
		m.Mode = core.ModeParallel
		m.RunError = ""
		m.Notice = fmt.Sprintf("workers set to %d", workers)
	case "serial":
		m.Mode = core.ModeSerial
		m.Workers = 0
		m.Notice = "execution mode set to serial"
		m.RunError = ""
	case "parallel":
		m.Mode = core.ModeParallel
		m.Notice = "execution mode set to parallel"
		m.RunError = ""
	case "logs":
		m.Focus = FocusLogs
		m.Notice = "focused output"
	case "history":
		m.openHistory()
		m.Notice = "opened history"
	case "clear-filter":
		m.clearTargetFilters()
	default:
		m.RunError = "unknown command: " + fields[0]
	}
	return m, nil
}

func (m Model) handleOverlayKey(keyName string, key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.ShowHelp {
		switch keyName {
		case "esc", "q", "enter":
			m.ShowHelp = false
		case "H":
			m.ShowHelp = false
			m.openHistory()
		}
		return m, nil
	}
	if m.ShowHistory {
		return m.handleHistoryKey(keyName, key)
	}
	if m.ShowOptions {
		return m.handleOptionsKey(keyName)
	}
	switch keyName {
	case "esc":
		if m.ConfirmRun {
			m.clearConfirmedRun()
		}
		m.ConfirmRun = false
		m.ConfirmCancelSelected = false
		m.confirmCancelTargetIDs = nil
		m.ConfirmCancelAll = false
		m.ConfirmQuit = false
		m.ConfirmQuitYes = false
	case "n":
		if m.ConfirmRun {
			m.clearConfirmedRun()
		}
		m.ConfirmRun = false
		m.ConfirmCancelSelected = false
		m.confirmCancelTargetIDs = nil
		m.ConfirmCancelAll = false
		m.ConfirmQuit = false
		m.ConfirmQuitYes = false
		m.Notice = "confirmation cancelled"
	case "tab":
		if m.ConfirmQuit {
			m.ConfirmQuitYes = !m.ConfirmQuitYes
		}
	case "enter", "y":
		if m.ConfirmRun {
			m.ConfirmRun = false
			if len(m.confirmRunTargets) > 0 {
				command := m.confirmRunCommand
				targets := append([]core.Target(nil), m.confirmRunTargets...)
				m.clearConfirmedRun()
				return m.beginRun(command, targets)
			}
			return m.startRun(true)
		}
		if m.ConfirmCancelSelected {
			m.ConfirmCancelSelected = false
			ids := append([]string(nil), m.confirmCancelTargetIDs...)
			m.confirmCancelTargetIDs = nil
			m.setCancellationNotice(m.cancelTargetIDs(ids))
			return m, nil
		}
		if m.ConfirmCancelAll {
			m.ConfirmCancelAll = false
			m.cancelAll()
			return m, nil
		}
		if m.ConfirmQuit {
			if keyName == "enter" && !m.ConfirmQuitYes {
				m.ConfirmQuit = false
				m.Notice = "confirmation cancelled"
				return m, nil
			}
			m.ConfirmQuit = false
			m.cancelAll()
			return m, tea.Quit
		}
		m.ShowHelp = false
	}
	return m, nil
}

func (m Model) handleHistoryKey(keyName string, key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.HistorySearching {
		switch keyName {
		case "esc":
			m.HistorySearching = false
		case "enter":
			if !m.hasHistorySelection() {
				if m.HistoryTab == historyTabCommands {
					m.RunError = "no history command matches"
				} else {
					m.RunError = "no project run matches"
				}
				return m, nil
			}
			m.HistorySearching = false
			return m.activateHistorySelection()
		case "ctrl+u":
			m.HistoryFilter = ""
			m.resetHistoryPositions()
			m.RunError = ""
		case "backspace":
			if m.HistoryFilter != "" {
				m.HistoryFilter = deleteLastRune(m.HistoryFilter)
				m.resetHistoryPositions()
				m.RunError = ""
			}
		case "up", "k":
			m.moveHistorySelection(-1)
		case "down", "j":
			m.moveHistorySelection(1)
		default:
			if key.Key().Text != "" {
				m.HistoryFilter += key.Key().Text
				m.resetHistoryPositions()
				m.RunError = ""
			}
		}
		return m, nil
	}
	switch keyName {
	case "esc":
		if m.HistoryDepth == historyDepthLogs {
			m.HistoryDepth = historyDepthTargets
			m.HistoryDetailOffset = 0
		} else if m.HistoryDepth == historyDepthTargets {
			m.HistoryDepth = historyDepthRuns
			m.HistoryDetailOffset = 0
		} else {
			m.ShowHistory = false
		}
	case "/":
		m.HistorySearching = true
	case "ctrl+u":
		m.HistoryFilter = ""
		m.resetHistoryPositions()
		m.RunError = ""
	case "[":
		m.HistoryTab = historyTabRuns
		m.HistoryDepth = historyDepthRuns
		m.HistoryDetailOffset = 0
	case "]":
		m.HistoryTab = historyTabCommands
		m.HistoryDepth = historyDepthRuns
		m.HistoryDetailOffset = 0
	case "up", "k":
		m.moveHistorySelection(-1)
	case "down", "j":
		m.moveHistorySelection(1)
	case "pageup", "pgup":
		if m.HistoryTab == historyTabRuns && m.HistoryDepth == historyDepthTargets {
			m.HistoryDetailOffset = min(m.maxHistoryDetailOffset(), m.HistoryDetailOffset+max(1, m.Height/2))
		}
	case "pagedown", "pgdown":
		if m.HistoryTab == historyTabRuns && m.HistoryDepth == historyDepthTargets {
			m.HistoryDetailOffset = max(0, m.HistoryDetailOffset-max(1, m.Height/2))
		}
	case "a":
		if m.HistoryTab == historyTabRuns && m.HistoryDepth == historyDepthTargets {
			m.HistoryShowAll = !m.HistoryShowAll
			m.HistoryTargetPos = 0
			m.HistoryDetailOffset = 0
		}
	case "enter":
		return m.activateHistorySelection()
	case "r":
		if m.HistoryTab == historyTabRuns {
			return m.reuseSelectedHistoryRun()
		}
	case "R":
		if m.HistoryTab == historyTabRuns {
			m.prepareHistoricalRerun()
		}
	}
	return m, nil
}

func (m Model) startRun(failedOnly bool) (tea.Model, tea.Cmd) {
	if m.Running || strings.TrimSpace(m.Command) == "" {
		if m.Running {
			m.Notice = "run already in progress"
		} else {
			m.openCommandOverlay()
			m.RunError = "command is empty; press : to edit"
			m.Notice = ""
		}
		return m, nil
	}
	targets := m.targetsForRun(failedOnly)
	if len(targets) == 0 {
		if len(m.Targets) == 0 {
			m.RunError = "no target directories found"
		} else if m.hasActiveTargetFilter() {
			m.RunError = "no selected targets; press a to select/unselect matches"
		} else {
			m.RunError = "no selected targets; press a to select/unselect all"
		}
		m.Focus = FocusTargets
		m.Notice = ""
		return m, nil
	}
	return m.beginRun(strings.TrimSpace(m.Command), targets)
}

func (m Model) beginRun(command string, targets []core.Target) (tea.Model, tea.Cmd) {
	if m.Running {
		m.Notice = "run already in progress"
		return m, nil
	}
	command = strings.TrimSpace(command)
	if command == "" {
		m.Focus = FocusCommand
		m.RunError = "command is empty; press c to edit"
		return m, nil
	}
	if len(targets) == 0 {
		m.RunError = "no selected targets"
		m.Focus = FocusTargets
		return m, nil
	}
	m.Command = command
	m.Focus = FocusTargets
	run, err := m.startLifecycle(m.lifecycleCtx, runpkg.Spec{
		Command:        command,
		Targets:        targets,
		Mode:           m.Mode,
		Workers:        m.Workers,
		FailFast:       m.FailFast,
		SaveLogs:       m.SaveLogs,
		DisableLogging: m.DisableLogging,
	})
	if err != nil {
		m.RunError = err.Error()
		m.Notice = ""
		return m, nil
	}
	m.clearOutputSelection()
	m.activeRun = run
	m.Running = true
	m.RunStarted = time.Time{}
	m.RunEnded = time.Time{}
	m.RunError = ""
	m.Notice = fmt.Sprintf("started %d target(s)", len(targets))
	m.addHistory(command)
	m.resetCommandHistoryNavigation()
	for _, target := range targets {
		m.Status[target.ID] = core.StatusQueued
		delete(m.Changes, target.ID)
		m.Logs[target.ID] = ""
		m.liveLogTruncated[target.ID] = false
		delete(m.TargetStarted, target.ID)
		delete(m.TargetEnded, target.ID)
	}
	m.ensureDirectoryOffset()
	spin := m.startSpinner()
	return m, tea.Batch(spin, waitForRunEvent(m.lifecycleCtx, run))
}

func (m Model) targetsForRun(failedOnly bool) []core.Target {
	targets := make([]core.Target, 0, len(m.Targets))
	for _, target := range m.Targets {
		if failedOnly {
			if m.Status[target.ID] != core.StatusFailed {
				continue
			}
			target.Selected = true
		}
		if target.Selected {
			targets = append(targets, target)
		}
	}
	return targets
}

func (m Model) applyRunEvent(next runEventMsg) (tea.Model, tea.Cmd) {
	if next.err != nil {
		if errors.Is(next.err, io.EOF) {
			m.activeRun = nil
			return m, nil
		}
		if errors.Is(next.err, context.Canceled) && m.lifecycleCtx.Err() != nil {
			return m, nil
		}
		m.RunError = next.err.Error()
		return m, nil
	}
	event := next.event
	if !event.Run.Started.IsZero() {
		m.RunStarted = event.Run.Started
	}
	if !event.Run.Ended.IsZero() {
		m.RunEnded = event.Run.Ended
	}
	if event.Target != nil {
		m.applyTargetSnapshot(*event.Target)
	}
	switch event.Kind {
	case runpkg.EventCommandHistoryFailed, runpkg.EventArchiveFailed:
		if event.Err != nil {
			m.RunError = event.Err.Error()
		}
	case runpkg.EventCompleted:
		for _, target := range event.Run.Targets {
			m.applyTargetSnapshot(target)
		}
		m.prependRunHistory(runHistoryEntry(event.Run))
		m.Running = false
		m.activeRun = nil
		m.Notice = m.completionNotice()
		return m, nil
	}
	if m.activeRun == nil {
		return m, nil
	}
	return m, waitForRunEvent(m.lifecycleCtx, m.activeRun)
}

func (m *Model) applyTargetSnapshot(target runpkg.TargetSnapshot) {
	id := target.Target.ID
	previousOutput := m.Logs[id]
	previousChanges, previousStatus := m.Changes[id], m.Status[id]
	m.Status[id] = target.Status
	if m.Changes == nil {
		m.Changes = make(map[string]core.ChangeSummary)
	}
	m.Changes[id] = target.Changes
	if previousChanges != target.Changes || previousStatus != target.Status {
		if m.hasActiveTargetFilter() {
			m.ensureCursorVisible()
		} else {
			m.ensureDirectoryOffset()
		}
	}
	if !target.Started.IsZero() {
		m.TargetStarted[id] = target.Started
	}
	if !target.Ended.IsZero() {
		m.TargetEnded[id] = target.Ended
	}
	if target.OutputTail != "" || target.OutputTruncated {
		m.Logs[id] = target.OutputTail
		m.liveLogTruncated[id] = target.OutputTruncated
	}
	if target.Status.Terminal() && target.Error != "" && !strings.Contains(m.Logs[id], target.Error) {
		if m.Logs[id] != "" && !strings.HasSuffix(m.Logs[id], "\n") {
			m.Logs[id] += "\n"
		}
		m.Logs[id] += target.Error
	}
	if m.outputSelection.active() && m.outputSelection.targetID == id && m.Logs[id] != previousOutput {
		delta := outputLineCount(m.Logs[id]) - outputLineCount(previousOutput)
		m.outputSelection.pendingLive += max(1, delta)
	}
}

func waitForRunEvent(ctx context.Context, run activeRun) tea.Cmd {
	if run == nil {
		return nil
	}
	return func() tea.Msg {
		event, err := run.Next(ctx)
		return runEventMsg{event: event, err: err}
	}
}

func deleteLastRune(value string) string {
	_, size := utf8.DecodeLastRuneInString(value)
	if size == 0 {
		return value
	}
	return value[:len(value)-size]
}

func runHistoryEntry(snapshot runpkg.Snapshot) history.RunEntry {
	entry := history.RunEntry{
		Command:   snapshot.Command,
		Total:     snapshot.Total,
		Succeeded: snapshot.Succeeded,
		Failed:    snapshot.Failed,
		Cancelled: snapshot.Cancelled,
		Time:      snapshot.Ended,
		Started:   snapshot.Started,
		Ended:     snapshot.Ended,
		LogID:     string(snapshot.LogID),
		Targets:   make([]history.TargetEntry, 0, len(snapshot.Targets)),
	}
	for _, target := range snapshot.Targets {
		entry.Targets = append(entry.Targets, history.TargetEntry{
			Changes:  target.Changes,
			ID:       target.Target.ID,
			RelPath:  target.Target.RelPath,
			Status:   target.Status,
			ExitCode: target.ExitCode,
			Error:    target.Error,
			Started:  target.Started,
			Ended:    target.Ended,
		})
	}
	return entry
}

func (m *Model) prependRunHistory(summary history.RunEntry) {
	if summary.Total == 0 {
		return
	}
	m.RunHistory = append([]history.RunEntry{summary}, m.RunHistory...)
	if len(m.RunHistory) > 100 {
		m.RunHistory = m.RunHistory[:100]
	}
}

func (m *Model) addHistory(command string) {
	command = strings.TrimSpace(command)
	if command == "" {
		return
	}
	unique := m.History[:0]
	for _, item := range m.History {
		if item != command {
			unique = append(unique, item)
		}
	}
	m.History = append([]string{command}, unique...)
	if len(m.History) > 50 {
		m.History = m.History[:50]
	}
}

func (m Model) View() tea.View {
	content := m.render()
	view := tea.NewView(content)
	view.AltScreen = true
	view.MouseMode = tea.MouseModeCellMotion
	view.WindowTitle = "runny"
	return view
}

func (m Model) render() string {
	var b strings.Builder
	width := m.Width
	if width > 0 && width < theme.MinWidth {
		return m.renderTooSmall(width, m.Height)
	}
	if width == 0 {
		width = 80
	}
	height := m.Height
	if height > 0 && height < theme.MinHeight {
		return m.renderTooSmall(width, height)
	}
	if height == 0 {
		height = theme.MinHeight
	}
	panelHeight, leftWidth, rightWidth := m.panelDimensions(width, height)

	b.WriteString(m.renderPanelPrefix(width))
	panels := m.renderPanelArea(width, panelHeight, leftWidth, rightWidth)
	if overlay := m.renderOverlay(width, panelHeight); overlay != "" {
		// A modal owns the focus: everything behind it is dimmed.
		b.WriteString(theme.Overlay(m.th.Dim(panels), overlay, width))
	} else {
		b.WriteString(panels)
	}
	b.WriteString("\n")
	b.WriteString(m.renderDashboard(width))
	b.WriteByte('\n')
	b.WriteString(m.renderFooter(width))
	rendered := b.String()
	if m.ShowHistory && !m.ShowHelp {
		return padRenderedHeight(rendered, width, height)
	}
	return rendered
}

func padRenderedHeight(rendered string, width, height int) string {
	for strings.Count(rendered, "\n")+1 < height {
		rendered += "\n" + strings.Repeat(" ", max(0, width))
	}
	return rendered
}

func panelDimensions(width int, height int) (panelHeight int, leftWidth int, rightWidth int) {
	return panelDimensionsForInput(width, height, 1)
}

func panelDimensionsForInput(width int, height int, inputRows int) (panelHeight int, leftWidth int, rightWidth int) {
	panelHeight = panelHeightForInput(height, inputRows)
	leftWidth, rightWidth = panelWidths(width, 0, 0)
	return panelHeight, leftWidth, rightWidth
}

func (m Model) panelDimensions(width int, height int) (panelHeight int, leftWidth int, rightWidth int) {
	contextRows := 1
	if m.hasOverlay() {
		contextRows = 0
	}
	inputRows := 1
	panelHeight, leftWidth, rightWidth = panelDimensionsForInput(width, height, inputRows)
	if m.panelSplitBasis > 0 {
		leftWidth, rightWidth = panelWidths(width, m.panelSplitWidth, m.panelSplitBasis)
	}
	panelHeight = max(10, panelHeight-contextRows)
	if m.Focus != FocusFilter {
		panelHeight = max(10, height-2-contextRows)
	}
	return panelHeight, leftWidth, rightWidth
}

func (m Model) paneFocusAt(x int, y int) (Focus, bool) {
	if m.Width < 60 || m.Height < 20 || m.hasOverlay() {
		return 0, false
	}
	panelHeight, leftWidth, rightWidth := m.panelDimensions(m.Width, m.Height)
	panelTop := strings.Count(m.renderPanelPrefix(m.Width), "\n")
	if y < panelTop || y >= panelTop+panelHeight {
		return 0, false
	}
	if m.Zoom || m.compactMode(m.Width) {
		if x < 0 || x >= m.singlePanelWidth(m.Width) {
			return 0, false
		}
		if m.Focus == FocusLogs {
			return FocusLogs, true
		}
		return FocusTargets, true
	}
	if x >= 0 && x < leftWidth {
		return FocusTargets, true
	}
	rightStart := leftWidth + theme.Space2
	if x >= rightStart && x < rightStart+rightWidth {
		return FocusLogs, true
	}
	return 0, false
}

func (m Model) directoryTargetAt(x int, y int) (int, bool) {
	focus, hit := m.paneFocusAt(x, y)
	if !hit || focus != FocusTargets {
		return 0, false
	}

	panelHeight, leftWidth, _ := m.panelDimensions(m.Width, m.Height)
	panelWidth := leftWidth
	if m.Zoom || m.compactMode(m.Width) {
		panelWidth = m.singlePanelWidth(m.Width)
	}
	if x <= 0 || x >= panelWidth-1 {
		return 0, false
	}

	const firstTargetRow = 3
	panelTop := strings.Count(m.renderPanelPrefix(m.Width), "\n")
	row := y - panelTop - firstTargetRow
	if row >= 0 {
		row /= m.changeRowHeight(panelWidth - 4)
	}
	visibleIndexes, offset, limit := m.visibleDirectoryRange(panelHeight)
	if row < 0 || row >= limit || offset+row >= len(visibleIndexes) {
		return 0, false
	}
	return visibleIndexes[offset+row], true
}

func (m Model) renderPanelPrefix(width int) string {
	if m.hasOverlay() {
		return ""
	}
	rows := []string{m.renderRunContext(width)}
	if filter := m.renderSubHeader(width); filter != "" {
		rows = append(rows, filter)
	}
	if len(rows) == 0 {
		return ""
	}
	return strings.Join(rows, "\n") + "\n"
}

func (m Model) renderRunContext(width int) string {
	command := strings.TrimSpace(m.Command)
	if command == "" {
		command = "not set"
	}
	selected := 0
	for _, target := range m.Targets {
		if target.Selected {
			selected++
		}
	}

	workers := "auto"
	if m.mode() == core.ModeSerial {
		workers = "1"
	} else if m.Workers > 0 {
		workers = strconv.Itoa(m.Workers)
	}

	sep := m.th.Sym.Sep()
	prefix := "command: "
	metadata := fmt.Sprintf("targets: %d/%d selected%smode: %s%sworkers: %s", selected, len(m.Targets), sep, m.mode(), sep, workers)
	if m.compactMode(width) {
		prefix = "cmd: "
		metadata = fmt.Sprintf("%d/%d selected%s%s/%s", selected, len(m.Targets), sep, m.mode(), workers)
	}
	commandWidth := max(1, width-theme.Space1-theme.Width(prefix)-theme.Width(sep)-theme.Width(metadata))
	line := m.th.Text.Muted.Render(prefix) +
		m.th.Text.Title.Render(m.th.Truncate(command, commandWidth)) +
		m.th.Text.Subtle.Render(sep) + m.th.Text.Muted.Render(metadata)
	return m.th.Bar(line, "", width)
}

func (m Model) hasOverlay() bool {
	return m.ShowHelp || m.ShowHistory || m.ShowCommand || m.ShowPalette || m.ShowOptions || m.ConfirmRun || m.ConfirmCancelSelected || m.ConfirmCancelAll || m.ConfirmQuit
}

func (m Model) renderPanelArea(width int, panelHeight int, leftWidth int, rightWidth int) string {
	compact := m.compactMode(width)
	if (m.Zoom || compact) && m.Focus == FocusLogs {
		return strings.Join(m.renderLogPanel(m.singlePanelWidth(width), panelHeight), "\n")
	}
	if m.Zoom || compact {
		return strings.Join(m.renderDirectoryPanel(m.singlePanelWidth(width), panelHeight), "\n")
	}
	left := m.renderDirectoryPanel(leftWidth, panelHeight)
	right := m.renderLogPanel(rightWidth, panelHeight)
	return theme.Columns(left, right)
}

// panelState is the state of a main panel: focused when it owns the keyboard.
func (m Model) panelState(focus Focus) theme.State {
	if m.Focus == focus {
		return theme.StateFocus
	}
	return theme.StateNormal
}

func (m Model) renderTooSmall(width int, height int) string {
	if width <= 0 {
		width = 40
	}
	if height <= 0 {
		height = 10
	}
	rows := []string{
		m.th.Text.Title.Render("runny"),
		"terminal too small",
		fmt.Sprintf("need at least %dx%d, got %dx%d", theme.MinWidth, theme.MinHeight, width, height),
		m.th.Text.Muted.Render("resize terminal to continue"),
	}
	lines := make([]string, 0, height)
	for i := 0; i < height; i++ {
		row := ""
		if i < len(rows) {
			row = rows[i]
		}
		lines = append(lines, m.th.Fit(theme.Gap(theme.Space1)+row, width))
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderOverlay(width int, height int) string {
	if m.ShowHistory && !m.ShowHelp {
		return m.renderHistoryOverlay(width, height)
	}
	title := ""
	var rows []string
	switch {
	case m.ShowHelp:
		title = "Keymap"
		rows = m.helpRows(width)
	case m.ShowPalette:
		title = "Command palette"
		rows = m.paletteRows(theme.ModalWidth(width) - theme.PanelChromeWidth)
	case m.ShowOptions:
		return m.renderOptionsOverlay(width, height)
	case m.ConfirmRun:
		return m.renderConfirm(width, "Rerun failed", false,
			fmt.Sprintf("%d failed target(s) will run again.", m.confirmedRunTargetCount()),
			m.confirmField("command", m.th.Truncate(m.confirmedRunCommand(), confirmSummaryWidth)),
			m.confirmField("targets", m.confirmedRunTargetSummary(confirmSummaryWidth)),
		)
	case m.ConfirmCancelSelected:
		return m.renderConfirm(width, "Cancel selected", true,
			fmt.Sprintf("%d selected active target(s) will be cancelled.", m.selectedActiveCount()),
			m.confirmField("scope", "selected running and queued targets only"),
			m.confirmField("targets", m.selectedActiveTargetSummary(confirmSummaryWidth)),
		)
	case m.ConfirmCancelAll:
		return m.renderConfirm(width, "Cancel all", true,
			fmt.Sprintf("%d active target(s) will be cancelled.", m.activeCount()),
			m.confirmField("breakdown", fmt.Sprintf("%d running, %d queued", m.statusCount(core.StatusRunning), m.statusCount(core.StatusQueued))),
			m.confirmField("scope", "running and queued targets only"),
			m.confirmField("targets", m.activeTargetSummary(confirmSummaryWidth)),
		)
	case m.ConfirmQuit:
		choices := m.renderQuitChoices()
		return strings.Join(m.th.Modal(theme.Modal{Width: width, Fit: true, Danger: true, Rows: []string{
			theme.Center(m.th.Tone(theme.ToneError, true).Render("Quit runny?"), theme.Width(choices)),
			choices,
		}}), "\n")
	case m.ShowCommand:
		return m.renderCommandOverlay(width, height)
	default:
		return ""
	}
	maxBoxHeight := height
	if len(rows)+theme.PanelChromeHeight <= height-theme.Space4 {
		maxBoxHeight = height - theme.Space4
	}
	boxHeight := max(theme.PanelChromeHeight+1, min(maxBoxHeight, len(rows)+theme.PanelChromeHeight))
	return strings.Join(m.th.Modal(theme.Modal{
		Title:  title,
		Rows:   m.th.ClipRows(rows, boxHeight-theme.PanelChromeHeight),
		Width:  width,
		Height: boxHeight,
	}), "\n")
}

// confirmSummaryWidth bounds the command and target summaries of a
// confirmation so they fit the narrowest modal.
const confirmSummaryWidth = 64

// confirmFieldWidth aligns the labels of confirmation details.
const confirmFieldWidth = 9

func (m Model) confirmField(label, value string) string {
	return m.th.Field(label, value, confirmFieldWidth)
}

// renderConfirm renders a yes/no confirmation. Enter confirms, so the confirm
// action is the focused button; destructive confirmations use the danger style.
func (m Model) renderConfirm(width int, title string, danger bool, body ...string) string {
	rows := append(body, "", theme.Buttons(
		m.th.Button("y Confirm", theme.StateFocus, danger),
		m.th.Button("n Cancel", theme.StateNormal, danger),
	))
	return strings.Join(m.th.Modal(theme.Modal{Title: title, Rows: rows, Width: width, Danger: danger}), "\n")
}

func (m Model) renderQuitChoices() string {
	yes, no := theme.StateNormal, theme.StateFocus
	if m.ConfirmQuitYes {
		yes, no = theme.StateFocus, theme.StateNormal
	}
	return theme.Buttons(m.th.Button("Yes", yes, true), m.th.Button("No", no, true))
}

// Bounds of the command editor modal.
const (
	commandModalMaxWidth  = 120
	commandModalMinHeight = 8
	commandModalMaxHeight = 14
)

func (m Model) renderCommandOverlay(width int, height int) string {
	boxWidth := min(width*90/100, commandModalMaxWidth)
	if boxWidth < theme.ModalMinWidth {
		boxWidth = width
	}
	boxWidth = max(theme.PanelChromeWidth, min(width, boxWidth))

	boxHeight := max(commandModalMinHeight, height*55/100)
	boxHeight = min(height, min(commandModalMaxHeight, boxHeight))
	boxHeight = max(theme.PanelChromeHeight+1, boxHeight)
	contentWidth := max(1, boxWidth-theme.PanelChromeWidth)
	contentHeight := max(1, boxHeight-theme.PanelChromeHeight)
	actionRow := max(0, contentHeight-1)
	inputRows := max(1, actionRow-1)
	rows, hiddenAbove, hiddenBelow := m.renderWrappedCommandInput(contentWidth, inputRows)
	title := "Run command"
	if hiddenAbove || hiddenBelow {
		marker := m.th.Sym.Scroll(hiddenAbove, hiddenBelow)
		if hiddenAbove && hiddenBelow {
			marker = m.th.Sym.UpDown
		}
		title += " " + marker
	}
	rows = rows[:min(len(rows), actionRow)]
	for len(rows) < actionRow {
		rows = append(rows, "")
	}
	rows = append(rows, m.th.Join(
		m.th.KeyHint("enter", "run"),
		m.th.KeyHint("esc", "cancel"),
		m.th.KeyHint(m.th.Sym.Up+"/"+m.th.Sym.Down, "history"),
	))
	return strings.Join(m.th.Panel(theme.Panel{Title: title, Rows: rows, Width: boxWidth, Height: boxHeight, State: theme.StateFocus}), "\n")
}

func (m Model) renderDashboard(width int) string {
	stats := m.statusCounts()
	duration := ""
	if !m.Running {
		duration = formatExecutionDuration(m.RunStarted, m.RunEnded)
		if duration == "-" {
			duration = ""
		}
	}
	if duration != "" {
		duration = m.th.Text.Muted.Render(duration)
	}
	message := ""
	switch {
	case m.RunError != "":
		message = m.th.ErrorMessage(m.RunError)
	case m.Notice != "":
		message = m.th.Message(theme.ToneInfo, m.Notice)
	}
	counters := func(compact bool) string {
		return m.th.Join(
			m.statusMetric(core.StatusRunning, stats[core.StatusRunning], compact),
			m.statusMetric(core.StatusQueued, stats[core.StatusQueued], compact),
			m.statusMetric(core.StatusSucceeded, stats[core.StatusSucceeded], compact),
			m.statusMetric(core.StatusFailed, stats[core.StatusFailed], compact),
			duration,
			message,
		)
	}
	right := m.th.Text.Muted.Render("follow:" + ternary(m.LogFollow, "on", "off"))
	fits := func(left string) bool {
		return theme.Space1+theme.Width(left)+theme.Space2+theme.Width(right) <= width
	}
	// When the bar is too narrow, counters drop their labels first, then the
	// follow indicator gives way to the message.
	left := counters(false)
	if !fits(left) {
		left = counters(true)
	}
	if !fits(left) && message != "" {
		return m.th.Bar(left, "", width)
	}
	return m.th.Bar(left, right, width)
}

func (m Model) renderSubHeader(width int) string {
	if m.Focus != FocusFilter {
		return ""
	}
	return strings.Join(m.commandInputBoxLines(width), "\n")
}

func (m Model) commandInputBoxLines(width int) []string {
	width = max(width, theme.PanelChromeWidth+theme.Width("Filter")+2)
	state := theme.StateFocus
	if parseTargetFilter(m.Filter).err != nil {
		state = theme.StateError
	}
	return m.th.Input("Filter", m.renderFilterInputValue(width-theme.PanelChromeWidth), width, state)
}

func (m Model) commandInputValue() string {
	if m.Focus == FocusFilter {
		return m.renderFilterInputValue(ansi.StringWidth(m.Filter) + 1)
	}
	if m.Focus == FocusCommand {
		return m.renderCommandInputValue(len([]rune(m.Command)) + 1)
	}
	return strings.TrimSpace(m.Command)
}

func (m Model) mode() core.ExecutionMode {
	if m.Mode == "" {
		return core.ModeParallel
	}
	return m.Mode
}

func (m Model) renderDirectoryPanel(width int, height int) []string {
	contentWidth := width - theme.PanelChromeWidth
	rows := []string{m.taskHeader(contentWidth)}
	visibleIndexes, offset, limit := m.visibleDirectoryRange(height)
	if len(visibleIndexes) > 0 {
		rows = append(rows, m.th.Text.Subtle.Render(m.directoryScrollLabel(offset, limit, len(visibleIndexes))))
	}
	count := 0
	for _, targetIndex := range visibleIndexes[offset:] {
		if count >= limit {
			break
		}
		target := m.Targets[targetIndex]
		rows = append(rows, strings.Split(m.renderTargetRow(targetIndex, target, contentWidth), "\n")...)
		count++
	}
	if count == 0 {
		rows = append(rows, m.directoryEmptyState()...)
	}
	return m.th.Panel(theme.Panel{Title: "Tasks", Rows: rows, Width: width, Height: height, State: m.panelState(FocusTargets)})
}

// directoryEmptyState explains why the task list shows no target.
func (m Model) directoryEmptyState() []string {
	filter := parseTargetFilter(m.Filter)
	switch {
	case !filter.active() && filter.err == nil && m.statusFilter == "":
		return m.th.EmptyState("No target directories found",
			"runny executes inside child directories of current cwd",
			"create directories or run from a project root")
	case filter.err != nil:
		return m.th.EmptyState("Invalid regex for /"+m.Filter,
			targetFilterErrorText(filter.err),
			"edit query, ctrl+u clears filter, esc returns to tasks")
	case m.statusFilter != "" && !filter.active():
		return m.th.EmptyState("No "+statusFilterLabel(m.statusFilter)+" targets",
			"press "+statusFilterKey(m.statusFilter)+" again or esc to clear the status filter")
	case m.statusFilter != "":
		return m.th.EmptyState("No "+statusFilterLabel(m.statusFilter)+" targets matching /"+m.Filter,
			"edit the path query or press esc to clear all filters")
	default:
		return m.th.EmptyState("No matches for /"+m.Filter,
			m.filterModeLabel()+" filter has no visible target",
			"edit query, ctrl+u clears filter, esc returns to tasks")
	}
}

func (m Model) visibleDirectoryRange(height int) ([]int, int, int) {
	visibleIndexes := m.visibleTargetIndexes()
	limit := max(1, height-4)
	if len(visibleIndexes) > 0 {
		limit = max(1, height-5)
	}
	limit = max(1, limit/m.changeRowHeight(m.directoryContentWidth()))
	offset := m.DirectoryOffset
	if offset < 0 {
		offset = 0
	}
	if offset > max(0, len(visibleIndexes)-1) {
		offset = max(0, len(visibleIndexes)-1)
	}
	return visibleIndexes, offset, limit
}

func (m Model) filterModeLabel() string {
	return parseTargetFilter(strings.TrimSpace(m.Filter)).modeLabel()
}

func (m Model) taskHeader(width int) string {
	if m.hasChanges() {
		return m.th.Text.TitleRest.Render(m.changeTaskHeader(width))
	}
	status := theme.PadRight("STATUS", targetStatusWidth)
	duration := theme.PadLeft("TIME", targetTimeWidth)
	return m.th.Text.TitleRest.Render(m.targetColumns("DIRECTORY", status, duration, width))
}

func (m Model) directoryScrollLabel(offset int, limit int, total int) string {
	end := min(total, offset+limit)
	sep := m.th.Sym.Sep()
	label := fmt.Sprintf("showing %d-%d of %d %s", offset+1, end, total, m.th.Sym.Scroll(offset > 0, end < total))
	if m.hasChanges() {
		label += sep + "P plan / A apply"
	}
	if m.statusFilter != "" {
		label += sep + "filter: " + statusFilterLabel(m.statusFilter)
	}
	return label
}

func (m Model) renderTargetRow(index int, target core.Target, width int) string {
	active := index == m.Cursor
	status := m.Status[target.ID]
	partial := !target.Selected && m.targetHasSelectedDescendant(target)
	checkbox := m.th.Sym.Checkbox(target.Selected, partial)
	fold := m.foldSymbol(target)
	name := m.renderTargetNamePlain(target)
	switch {
	case m.Focus == FocusFilter:
		// While filtering, every row shows where the query matched.
		name = m.renderTargetName(target)
		fold = m.th.Text.Muted.Render(fold)
	case partial && !active:
		checkbox = m.th.Text.Accent.Render(checkbox)
	case !target.Selected && !partial && !active:
		// Targets that will not run recede.
		checkbox = m.th.Text.Muted.Render(checkbox)
		fold = m.th.Text.Muted.Render(fold)
		name = m.th.Text.Muted.Render(name)
	}
	left := m.th.CursorPrefix(active) + checkbox + theme.Gap(theme.Space1) + fold + theme.Gap(theme.Space1) + name
	if m.hasChanges() {
		return m.renderChangeTargetRow(left, target, status, active, width)
	}
	if active {
		return m.renderActiveTargetRow(left, target.ID, status, width)
	}
	return m.targetColumns(left, m.renderRowStatus(status), m.renderRowTime(target.ID, status), width)
}

const (
	targetStatusWidth       = 11
	targetTimeWidth         = 7
	targetDirectoryGap      = theme.Space2
	targetTimeGap           = theme.Space1
	targetMinDirectoryWidth = 8
)

// targetColumnsFit reports whether the status and time columns fit beside a
// usable directory column.
func targetColumnsFit(width int) bool {
	return width >= targetStatusWidth+targetTimeWidth+targetDirectoryGap+targetTimeGap+targetMinDirectoryWidth
}

func targetDirectoryWidth(width int) int {
	return width - targetStatusWidth - targetTimeWidth - targetDirectoryGap - targetTimeGap
}

func (m Model) targetColumns(left string, status string, duration string, width int) string {
	if !targetColumnsFit(width) {
		return m.th.Truncate(left, width)
	}
	return m.th.Fit(left, targetDirectoryWidth(width)) + theme.Gap(targetDirectoryGap) + status + theme.Gap(targetTimeGap) + duration
}

// renderActiveTargetRow fills the directory column of the cursor row with the
// selection style and keeps the status and time columns in their own tone.
func (m Model) renderActiveTargetRow(left string, targetID string, status core.Status, width int) string {
	if !targetColumnsFit(width) {
		return m.th.ListRow(left, width, theme.StateSelected)
	}
	return m.th.ListRow(left, targetDirectoryWidth(width)+targetDirectoryGap, theme.StateSelected) +
		m.renderRowStatus(status) + theme.Gap(targetTimeGap) + m.renderRowTime(targetID, status)
}

func (m Model) foldSymbol(target core.Target) string {
	if len(target.Children) > 0 && target.Folded && !m.hasActiveTargetFilter() {
		return m.th.Sym.Collapsed
	}
	if len(target.Children) > 0 {
		return m.th.Sym.Expanded
	}
	return theme.Gap(theme.Width(m.th.Sym.Expanded))
}

func (m Model) renderRowStatus(status core.Status) string {
	return m.renderStatus(status, m.th.Fit(m.statusLabel(status), targetStatusWidth))
}

func (m Model) renderRowTime(targetID string, status core.Status) string {
	return m.renderStatus(status, m.th.FitLeft(m.targetDuration(targetID, status), targetTimeWidth))
}

func (m Model) targetDuration(targetID string, status core.Status) string {
	started := m.TargetStarted[targetID]
	if started.IsZero() {
		return m.th.Sym.Dash
	}
	ended := m.TargetEnded[targetID]
	if ended.IsZero() {
		if status != core.StatusRunning {
			return m.th.Sym.Dash
		}
		if m.now == nil {
			ended = time.Now()
		} else {
			ended = m.now()
		}
	}
	duration := formatExecutionDuration(started, ended)
	if duration == "-" {
		return m.th.Sym.Dash
	}
	return duration
}

func (m Model) renderTargetName(target core.Target) string {
	name := targetName(target)
	if target.Name != "" {
		name = target.Name
	}
	return m.treeGuidePlain(target) + m.renderTargetDisplayNameForPath(name, strings.Trim(target.RelPath, "/"))
}

func (m Model) renderTargetNamePlain(target core.Target) string {
	name := targetName(target)
	if target.Name != "" {
		name = target.Name
	}
	return m.treeGuidePlain(target) + name
}

// treeGuidePlain indents a nested target by one Space2 step per level.
func (m Model) treeGuidePlain(target core.Target) string {
	if target.Depth <= 1 || target.ParentID == "" {
		return ""
	}
	return theme.Gap(theme.Space2 * (target.Depth - 1))
}

func (m Model) targetByID(id string) (core.Target, bool) {
	for _, target := range m.Targets {
		if target.ID == id {
			return target, true
		}
	}
	return core.Target{}, false
}

func (m Model) targetIndexByID(id string) (int, bool) {
	for i, target := range m.Targets {
		if target.ID == id {
			return i, true
		}
	}
	return 0, false
}

func (m Model) targetSubtreeIndexes(index int) []int {
	if index < 0 || index >= len(m.Targets) {
		return nil
	}
	indexes := []int{index}
	seen := map[string]bool{m.Targets[index].ID: true}
	var walk func(core.Target)
	walk = func(target core.Target) {
		for _, childID := range target.Children {
			if seen[childID] {
				continue
			}
			childIndex, ok := m.targetIndexByID(childID)
			if !ok {
				continue
			}
			seen[childID] = true
			indexes = append(indexes, childIndex)
			walk(m.Targets[childIndex])
		}
	}
	walk(m.Targets[index])
	return indexes
}

func (m Model) targetHasSelectedDescendant(target core.Target) bool {
	for _, childID := range target.Children {
		childIndex, ok := m.targetIndexByID(childID)
		if !ok {
			continue
		}
		child := m.Targets[childIndex]
		if child.Selected || m.targetHasSelectedDescendant(child) {
			return true
		}
	}
	return false
}

func (m Model) renderTargetDisplayName(name string) string {
	return m.renderTargetDisplayNameForPath(name, name)
}

func (m Model) renderTargetDisplayNameForPath(name string, path string) string {
	if m.Focus == FocusFilter && m.hasActiveTargetFilter() {
		filter := parseTargetFilter(m.Filter)
		if filter.mode == targetFilterModeRegex && filter.err == nil {
			return m.highlightMatchRanges(name, visibleMatchRanges(name, path, filter.matchRanges(path)))
		}
		return m.highlightMatch(name)
	}
	parent, base := splitTargetPath(name)
	if parent == "" {
		return base
	}
	return m.th.Text.Muted.Render(parent+"/") + base
}

func visibleMatchRanges(value string, source string, ranges []filterMatchRange) []filterMatchRange {
	if !strings.HasSuffix(source, value) {
		return nil
	}
	offset := len(source) - len(value)
	visible := make([]filterMatchRange, 0, len(ranges))
	for _, match := range ranges {
		start := max(match.start, offset)
		end := min(match.end, len(source))
		if start < end {
			visible = append(visible, filterMatchRange{start: start - offset, end: end - offset})
		}
	}
	return visible
}

func targetName(target core.Target) string {
	value := strings.Trim(target.RelPath, "/")
	if value == "" {
		return target.ID
	}
	return value
}

func splitTargetPath(value string) (string, string) {
	value = strings.Trim(value, "/")
	index := strings.LastIndex(value, "/")
	if index < 0 {
		return "", value
	}
	return value[:index], value[index+1:]
}

func (m Model) renderLogPanel(width int, height int) []string {
	lines := []string{}
	title := "Output"
	sym := m.th.Sym
	contentWidth := max(1, width-theme.PanelChromeWidth)
	contentHeight := max(1, height-theme.PanelChromeHeight)
	if len(m.Targets) > 0 && m.Cursor >= 0 && m.Cursor < len(m.Targets) {
		target := m.Targets[m.Cursor]
		heading := fmt.Sprintf("Output %s %s [%s]", sym.Dash, target.RelPath, outputStatusLabel(m.Status[target.ID]))
		if m.outputSelection.active() && m.outputSelection.targetID == target.ID {
			lines = append(lines, m.renderSelectedOutputRows(contentWidth, contentHeight)...)
			selectionStatus := "SELECT"
			if m.outputSelection.pendingLive > 0 {
				selectionStatus += fmt.Sprintf("%s+%d live", sym.Sep(), m.outputSelection.pendingLive)
			}
			title = fmt.Sprintf("%s%s%s%s%d lines", heading, sym.Sep(), selectionStatus, sym.Sep(), outputLineCount(m.outputSelection.snapshot))
		} else {
			lines = append(lines, m.renderOutputLines(target.ID, contentWidth, contentHeight)...)
			title = fmt.Sprintf("%s%sfollow:%s%s%d lines", heading, sym.Sep(), ternary(m.LogFollow, "on", "off"), sym.Sep(), m.cachedOutputLineCount(target.ID))
		}
	}
	panel := m.th.Panel(theme.Panel{Title: title, Rows: lines, Width: width, Height: height, State: m.panelState(FocusLogs)})
	if toast := m.renderCopyToast(width); len(toast) > 0 {
		panel = theme.OverlayCorner(panel, toast, theme.Space2, theme.Space1)
	}
	return panel
}

func outputStatusLabel(status core.Status) string {
	switch status {
	case core.StatusQueued:
		return "QUEUE"
	case core.StatusRunning:
		return "RUN"
	case core.StatusSucceeded:
		return "OK"
	case core.StatusFailed:
		return "FAIL"
	case core.StatusCancelled:
		return "CANCEL"
	case core.StatusSkipped:
		return "SKIP"
	default:
		return "IDLE"
	}
}

func (m Model) renderOutputLines(targetID string, width, height int) []string {
	if m.Logs[targetID] == "" {
		return nil
	}
	return viewportRows(m.configuredOutputViewport(targetID, width, height))
}

func (m Model) cachedOutputLineCount(targetID string) int {
	if m.outputLayout != nil && m.outputLayout.width > 0 && m.outputLayout.text == m.Logs[targetID] {
		return m.outputLayout.lineCount
	}
	return outputLineCount(m.Logs[targetID])
}

// logStyle is the style of one output line: error lines stand out.
// logStyle is the style of one output line: error lines stand out.
func (m Model) logStyle(line string) lipgloss.Style {
	return m.logLineStyle(logLineIsError(line))
}

func (m Model) logLineStyle(isError bool) lipgloss.Style {
	if isError {
		return m.th.Text.Error
	}
	return m.th.Text.Body
}

func (m Model) hiddenByFold(target core.Target) bool {
	parentID := target.ParentID
	for parentID != "" {
		found := false
		for _, candidate := range m.Targets {
			if candidate.ID == parentID {
				if candidate.Folded {
					return true
				}
				parentID = candidate.ParentID
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return false
}

func (m Model) renderFooter(width int) string {
	hints := []string{}
	if m.ShowHelp {
		hints = []string{"? close", "q close", "esc close", "H history"}
	} else if m.ShowHistory {
		_, hints = m.historyFooterKeys()
	} else if m.ShowPalette {
		hints = []string{"enter choose", "up/down choose", "ctrl+u clear", "esc close", "? help"}
	} else if m.ShowOptions {
		if m.selectedSessionOption() == optionWorkers {
			hints = fittingHints(width,
				[]string{"+/- adjust", "a auto", "up/down choose", "left/right category", "esc/O close"},
				[]string{"+/- adjust", "a auto", "up/down choose", "esc close"})
		} else {
			hints = fittingHints(width,
				[]string{"space/enter toggle", "left/right category", "up/down choose", "esc/O close", "? help"},
				[]string{"space toggle", "right next", "esc close", "? help"})
		}
	} else if m.ConfirmRun {
		hints = []string{"y confirm", "enter confirm", "n cancel", "esc cancel"}
	} else if m.ConfirmCancelSelected {
		hints = []string{"y confirm", "enter confirm", "n cancel", "esc cancel"}
	} else if m.ConfirmCancelAll {
		hints = []string{"y confirm", "enter confirm", "n cancel", "esc cancel"}
	} else if m.ConfirmQuit {
		hints = []string{"tab switch", "enter choose", "y yes", "n no", "esc cancel"}
	} else {
		switch m.Focus {
		case FocusCommand:
			hints = fittingHints(width,
				[]string{"enter run", "esc cancel", "up/down history", "ctrl+u clear", "? help", "ctrl+c quit"},
				[]string{"enter run", "esc cancel", "up/down history", "? help"},
				[]string{"enter run", "esc cancel", "? help"})
		case FocusFilter:
			hints = fittingHints(width,
				[]string{"type fuzzy", "' exact", "re: regex", "left/right edit", "up/down history", "ctrl+u clear", "enter/esc tasks", "? help"},
				[]string{"type fuzzy", "left/right edit", "up/down history", "ctrl+u clear", "enter/esc", "? help"},
				[]string{"left/right edit", "up/down hist", "ctrl+u clear", "enter/esc tasks", "? help"},
				[]string{"left/right edit", "up/down hist", "esc", "? help"})
		case FocusLogs:
			if m.outputSelection.active() {
				hints = fittingHints(width,
					[]string{"SELECT", "y copy", "esc clear", "pgup/pgdn scroll", "tab tasks", "? help"},
					[]string{"SELECT", "y copy", "esc clear", "tab tasks", "? help"})
			} else {
				hints = fittingHints(width,
					[]string{"y copy all", "pgup/pgdn scroll", "f follow", "tab tasks", "? help", "q quit"},
					[]string{"y copy", "f follow", "tab tasks", "? help", "q quit"})
			}
		default:
			full := []string{": command", "space select", "f/r/o status", "O options", "x cancel", "tab output", "? help", "q quit"}
			compact := []string{": cmd", "space sel", "f/r/o stat", "O opts", "tab pane", "? help", "q quit"}
			narrow := []string{"space sel", "f/r/o", "O op", "tab out", "? help", "q quit"}
			if m.hasActiveTargetFilter() {
				full[2], compact[2], narrow[1] = "esc clear filter", "esc clear", "esc clear"
			}
			minimal := []string{"space sel", "tab out", "? help", "q quit"}
			if !m.hasActiveRuns() && m.failedCount() > 0 {
				full = append([]string{"R failed"}, full...)
				compact = append([]string{"R failed"}, compact...)
				narrow = append([]string{"R failed"}, narrow...)
				minimal = append([]string{"R failed"}, minimal...)
			}
			hints = fittingHints(width, full, compact, narrow, minimal)
		}
	}
	return m.th.HelpBar(footerHints(trimHints(hints, width)), width)
}

// trimHints drops hints until the help bar fits width without truncating a
// label. Hint lists start with the main actions and end with the way out and
// help, so hints go from the middle: the last two always stay. The keymap
// (?) lists whatever was dropped.
func trimHints(hints []string, width int) []string {
	const keptTail = 2
	trimmed := append([]string(nil), hints...)
	for len(trimmed) > keptTail+1 && theme.HelpBarWidth(footerHints(trimmed)) > width {
		drop := len(trimmed) - keptTail - 1
		trimmed = append(trimmed[:drop], trimmed[drop+1:]...)
	}
	return trimmed
}

// fittingHints returns the first variant whose help bar fits width without
// truncating a label, or the last one when none does. Variants go from the
// most to the least detailed.
func fittingHints(width int, variants ...[]string) []string {
	for _, variant := range variants {
		if theme.HelpBarWidth(footerHints(variant)) <= width {
			return variant
		}
	}
	return variants[len(variants)-1]
}

// footerHints converts "key label" strings into help bar hints. "SELECT" and
// entries starting with "no" are mode labels without a key.
func footerHints(raw []string) []theme.Hint {
	hints := make([]theme.Hint, 0, len(raw))
	for _, hint := range raw {
		hints = append(hints, parseFooterHint(hint))
	}
	return hints
}

func parseFooterHint(hint string) theme.Hint {
	if hint == "SELECT" {
		return theme.Hint{Label: hint}
	}
	key, label, ok := strings.Cut(hint, " ")
	if !ok {
		return theme.Hint{Key: hint}
	}
	if key == "no" {
		return theme.Hint{Label: titleFooterLabel(hint)}
	}
	return theme.Hint{Key: key, Label: titleFooterLabel(label)}
}

func titleFooterLabel(label string) string {
	if label == "" {
		return label
	}
	return strings.ToUpper(label[:1]) + label[1:]
}

// compactMode reports whether the terminal is too narrow for two panels.
func (m Model) compactMode(width int) bool {
	return width < theme.BreakCompact
}

func (m Model) singlePanelWidth(width int) int {
	return width
}

func (m Model) highlightMatch(value string) string {
	filter := parseTargetFilter(m.Filter)
	if !filter.active() || filter.err != nil {
		return value
	}
	if filter.mode == targetFilterModeRegex {
		return m.highlightMatchRanges(value, filter.matchRanges(value))
	}
	return m.highlightQuery(value, filter.query, filter.mode == targetFilterModeExact)
}

// highlightQuery marks where query matches value: the first literal match,
// or, unless exact, the fuzzy-matched characters.
func (m Model) highlightQuery(value, query string, exact bool) string {
	index := indexFold(value, query)
	if index < 0 {
		if exact {
			return value
		}
		return m.highlightFuzzyMatch(value, query)
	}
	end := index + len(query)
	return value[:index] + m.th.Text.Match.Render(value[index:end]) + value[end:]
}

func (m Model) highlightMatchRanges(value string, ranges []filterMatchRange) string {
	if len(ranges) == 0 {
		return value
	}
	var b strings.Builder
	last := 0
	for _, match := range ranges {
		b.WriteString(value[last:match.start])
		b.WriteString(m.th.Text.Match.Render(value[match.start:match.end]))
		last = match.end
	}
	b.WriteString(value[last:])
	return b.String()
}

func (m Model) highlightFuzzyMatch(value string, query string) string {
	indexes := fuzzyIndexesFold(value, query)
	if len(indexes) == 0 {
		return value
	}
	matched := make(map[int]struct{}, len(indexes))
	for _, index := range indexes {
		matched[index] = struct{}{}
	}
	var b strings.Builder
	for index, r := range value {
		if _, ok := matched[index]; ok {
			b.WriteString(m.th.Text.Match.Render(string(r)))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (m Model) helpRows(width ...int) []string {
	columns := 3
	if len(width) > 0 && width[0] < helpThreeColumnWidth {
		columns = 2
	}
	sym := m.th.Sym
	orKeys := " " + sym.Separator + " "
	sections := []helpSection{
		{
			id:    "global",
			title: "Global",
			bindings: []helpBinding{
				helpBindingFrom(defaultKeys.Help),
				helpBindingFrom(defaultKeys.Filter),
				helpBindingFrom(defaultKeys.Command),
				helpBindingFrom(defaultKeys.Options),
				helpBindingFrom(defaultKeys.Palette),
				helpBindingFrom(defaultKeys.History),
				helpBindingFrom(defaultKeys.Quit),
				helpBindingFrom(defaultKeys.NextPane),
				helpBindingFrom(defaultKeys.Zoom),
				helpBindingFrom(defaultKeys.Escape),
				helpBindingFrom(defaultKeys.ConfirmQuit),
			},
		},
		{
			id:    "options",
			title: "Options",
			bindings: []helpBinding{
				{"O", "open/close"}, {"left/right", "category"}, {"h/l", "category"},
				{"1/2/3", "category"}, {"up/down", "choose"}, {"j/k", "choose"},
				{"space/enter", "toggle"}, {"+/-", "adjust workers"}, {"a", "workers auto"}, {"esc", "close"},
			},
		},
		{
			id:    "input",
			title: "Input and filter",
			bindings: []helpBinding{
				{":", "run command"}, {"type/backspace", "edit text"}, {"left/right", "cursor; shift selects"},
				{"alt+left/right", "word; shift selects"}, {"home/end", "edge; shift selects"}, {"up/down", "input history"},
				{"ctrl+u", "clear"}, {"/", "fuzzy filter"}, {"'/re:", "exact/regex filter"},
			},
		},
		{
			id:    "tasks",
			title: "Tasks",
			bindings: []helpBinding{
				{"up/down" + orKeys + "j/k", "move"}, {"n/N", "next/prev match"}, {"g/G", "first/last"},
				{"space", "toggle select tree"}, {"a", m.bulkSelectionLabel()}, {"f/r/o", "failed/running/ok"},
				{"left/right" + orKeys + "h/l", "fold/unfold"}, {"enter", "run selected"}, {"del/x", "cancel selected"},
			},
		},
		{
			id:    "runs",
			title: "Runs and status",
			bindings: []helpBinding{
				{"R", "rerun failed"}, {"spinner", "running"}, {sym.Queued, "queued"}, {sym.Success, "ok"},
				{sym.Failure, "failed"}, {sym.Cancelled, "cancelled"},
			},
		},
		{
			id:    "palette",
			title: "Palette",
			bindings: []helpBinding{
				{"run", "run"}, {"options", "session options"}, {"workers N|auto", "workers"}, {"serial", "serial"},
				{"parallel", "parallel"}, {"failed", "select failed"},
				{"rerun-failed", "rerun failed"}, {"cancel", "cancel target"},
				{"cancel-all", "cancel active"}, {"history", "history"},
				{"type", "fuzzy"}, {"'", "exact"}, {"enter", "choose"}, {"esc", "close"},
			},
		},
		{
			id:    "history",
			title: "History",
			bindings: []helpBinding{
				{"H", "open history"}, {"[/]", "switch runs/commands"},
				{"/", "search active tab"}, {"'", "exact match"}, {"up/down", "choose"},
				{"enter", "inspect run or logs"}, {"r", "reuse run command"},
				{"R", "rerun historical failures"}, {"a", "failures/all targets"},
				{"ctrl+u", "clear search"}, {"esc", "back/close"},
			},
		},
		{
			id:    "preview",
			title: "Output",
			bindings: []helpBinding{
				helpBindingFromKey(defaultKeys.PageUp, 0, "scroll up"),
				helpBindingFromKey(defaultKeys.PageUp, 1, "scroll up"),
				helpBindingFromKey(defaultKeys.PageDown, 0, "scroll down"),
				helpBindingFromKey(defaultKeys.PageDown, 1, "scroll down"),
				helpBindingFrom(defaultKeys.HalfPageUp),
				helpBindingFrom(defaultKeys.HalfPageDown),
				helpBindingFrom(defaultKeys.Follow),
				helpBindingFrom(defaultKeys.Copy),
				{"mouse drag", "select text"},
				{"drag divider", "resize panes"},
			},
		},
	}
	activeID := m.activeHelpSectionID()
	ordered := make([]helpSection, 0, len(sections))
	for _, section := range sections {
		if section.id == activeID {
			ordered = append(ordered, section)
			break
		}
	}
	for _, section := range sections {
		if section.id != activeID {
			ordered = append(ordered, section)
		}
	}
	rows := make([]string, 0, 24)
	for i, section := range ordered {
		if i > 0 {
			rows = append(rows, "")
		}
		rows = append(rows, m.th.Section(section.title))
		rows = append(rows, m.formatHelpBindings(section.bindings, columns)...)
	}
	return rows
}

// Keymap layout: three columns of fixed-width cells on wide terminals.
const (
	helpThreeColumnWidth = 96
	helpCellWidth        = 28
)

func (m Model) formatHelpBindings(bindings []helpBinding, columns int) []string {
	if columns < 1 {
		columns = 1
	}
	rows := make([]string, 0, (len(bindings)+columns-1)/columns)
	for i := 0; i < len(bindings); i += columns {
		cells := make([]string, 0, columns)
		for j := 0; j < columns && i+j < len(bindings); j++ {
			binding := bindings[i+j]
			cells = append(cells, theme.PadRight(m.th.KeyHint(binding.key, binding.description), helpCellWidth))
		}
		rows = append(rows, theme.Indent(strings.Join(cells, theme.Gap(theme.Space1))))
	}
	return rows
}

type helpSection struct {
	id       string
	title    string
	bindings []helpBinding
}

type helpBinding struct {
	key         string
	description string
}

func (m Model) activeHelpSectionID() string {
	switch {
	case m.ShowOptions:
		return "options"
	case m.ShowPalette:
		return "palette"
	case m.ShowHistory:
		return "history"
	case m.ConfirmRun || m.ConfirmCancelSelected || m.ConfirmCancelAll || m.hasActiveRuns():
		return "runs"
	case m.Focus == FocusCommand || m.Focus == FocusFilter:
		return "input"
	case m.Focus == FocusLogs:
		return "preview"
	default:
		return "tasks"
	}
}

// paletteNameWidth is the width of the command name column of the palette.
const paletteNameWidth = 16

func (m Model) paletteRows(width int) []string {
	input := m.Palette
	if input == "" {
		input = m.th.Placeholder("type command")
	}
	matches := m.filteredPaletteCommands()
	summary := m.th.Join(
		m.th.Text.Subtle.Render("0 matches"),
		m.th.KeyHint("ctrl+u", "clear"),
		m.th.KeyHint("esc", "close"),
	)
	if len(matches) > 0 {
		selected := matches[min(m.PalettePos, len(matches)-1)].Name
		if strings.Contains(selected, " ") {
			selected = "command"
		}
		summary = m.th.Join(
			m.th.Text.Subtle.Render(fmt.Sprintf("%d fuzzy match(es)", len(matches))),
			m.th.KeyHint("enter", selected),
			m.th.KeyHint("esc", "close"),
			m.th.KeyHint(m.th.Sym.Up+m.th.Sym.Down, "choose"),
		)
	}
	rows := []string{m.th.Text.Key.Render(":") + theme.Gap(theme.Space1) + input}
	panelHeight, _, _ := m.panelDimensions(max(theme.MinWidth, m.Width), m.Height)
	compact := m.Height > 0 && panelHeight-theme.PanelChromeHeight < len(matches)+3
	if !compact {
		rows = append(rows, summary, "")
	}
	if len(matches) == 0 {
		return append(rows, m.th.EmptyState("No command matches", "backspace or ctrl+u to edit")...)
	}
	for i, command := range matches {
		name := m.highlightPaletteMatch(command.Name)
		description := m.highlightPaletteMatch(command.Description)
		line := m.th.CursorPrefix(i == m.PalettePos) + theme.PadRight(name, paletteNameWidth) + description
		state := theme.StateNormal
		if i == m.PalettePos {
			state = theme.StateSelected
		}
		rows = append(rows, m.th.ListRow(line, width, state))
	}
	return rows
}

func (m Model) highlightPaletteMatch(value string) string {
	return m.highlightSearch(value, m.Palette)
}

func (m Model) highlightHistoryMatch(value string) string {
	return m.highlightSearch(value, m.HistoryFilter)
}

// highlightSearch marks the matches of a palette or history search query.
func (m Model) highlightSearch(value, search string) string {
	query, exact := filterQuery(strings.TrimSpace(search))
	if query == "" {
		return value
	}
	return m.highlightQuery(value, query, exact)
}

func formatHistoryTime(value time.Time) string {
	if value.IsZero() {
		return "-"
	}
	now := time.Now()
	if value.After(now) {
		return "now"
	}
	delta := now.Sub(value)
	switch {
	case delta < time.Minute:
		return "now"
	case delta < time.Hour:
		return fmt.Sprintf("%dm", int(delta.Minutes()))
	case delta < 24*time.Hour:
		return fmt.Sprintf("%dh", int(delta.Hours()))
	default:
		return value.Format("Jan02")
	}
}

func (m *Model) previousCommandHistory() {
	if len(m.History) == 0 {
		return
	}
	if m.CommandHistoryPos < 0 {
		m.CommandDraft = m.Command
		m.CommandHistoryPos = 0
	} else if m.CommandHistoryPos < len(m.History)-1 {
		m.CommandHistoryPos++
	}
	m.Command = m.History[m.CommandHistoryPos]
	m.moveCommandCursorToEnd()
}

func (m *Model) nextCommandHistory() {
	if m.CommandHistoryPos < 0 {
		return
	}
	if m.CommandHistoryPos == 0 {
		m.CommandHistoryPos = -1
		m.Command = m.CommandDraft
		m.moveCommandCursorToEnd()
		m.CommandDraft = ""
		return
	}
	m.CommandHistoryPos--
	m.Command = m.History[m.CommandHistoryPos]
	m.moveCommandCursorToEnd()
}

func (m *Model) resetCommandHistoryNavigation() {
	m.CommandHistoryPos = -1
	m.CommandDraft = ""
}

func (m *Model) toggleFocused() {
	if len(m.Targets) == 0 {
		return
	}
	m.ensureCursorVisible()
	indexes := m.targetSubtreeIndexes(m.Cursor)
	selected := !m.Targets[m.Cursor].Selected
	for _, index := range indexes {
		m.Targets[index].Selected = selected
	}
	state := "deselected"
	if selected {
		state = "selected"
	}
	m.Notice = state + " " + m.Targets[m.Cursor].RelPath
	m.RunError = ""
}

func (m *Model) cycleFocus(_ int) {
	switch m.Focus {
	case FocusTargets:
		m.Focus = FocusLogs
	case FocusLogs:
		m.Focus = FocusTargets
	default:
		m.Focus = FocusTargets
	}
}

func (m *Model) toggleAllSelected() {
	indexes := make([]int, len(m.Targets))
	for i := range m.Targets {
		indexes[i] = i
	}
	filtered := m.hasActiveTargetFilter()
	if filtered {
		indexes = m.matchingTargetIndexes()
		if len(indexes) == 0 {
			m.Notice = "no matching targets"
			m.RunError = ""
			return
		}
	}

	selectScope := false
	for _, i := range indexes {
		if !m.Targets[i].Selected {
			selectScope = true
			break
		}
	}

	selectedOutsideFilter := 0
	if filtered {
		matches := make([]bool, len(m.Targets))
		for _, i := range indexes {
			matches[i] = true
		}
		for i := range m.Targets {
			if !matches[i] && m.Targets[i].Selected {
				selectedOutsideFilter++
			}
			m.Targets[i].Selected = false
		}
	}
	for _, i := range indexes {
		m.Targets[i].Selected = selectScope
	}

	switch {
	case filtered && selectScope && selectedOutsideFilter > 0:
		m.Notice = fmt.Sprintf("selected %d matching target(s); deselected %d outside filter", len(indexes), selectedOutsideFilter)
	case filtered && selectScope:
		m.Notice = fmt.Sprintf("selected %d matching target(s)", len(indexes))
	case filtered:
		m.Notice = fmt.Sprintf("deselected %d target(s)", len(indexes)+selectedOutsideFilter)
	case selectScope:
		m.Notice = fmt.Sprintf("selected all %d target(s)", len(indexes))
	default:
		m.Notice = fmt.Sprintf("deselected all %d target(s)", len(indexes))
	}
	m.RunError = ""
}

func (m Model) bulkSelectionLabel() string {
	if m.hasActiveTargetFilter() {
		return "select/unselect matches"
	}
	return "select/unselect all"
}

func (m *Model) selectFailedTargets() {
	count := 0
	for i := range m.Targets {
		m.Targets[i].Selected = m.Status[m.Targets[i].ID] == core.StatusFailed
		if m.Targets[i].Selected {
			count++
		}
	}
	m.ensureCursorVisible()
	if count == 0 {
		m.Notice = "no failed targets to select"
	} else {
		m.Notice = fmt.Sprintf("selected %d failed target(s)", count)
	}
	m.RunError = ""
}

func (m *Model) setFolded(folded bool) {
	if len(m.Targets) == 0 {
		return
	}
	m.ensureCursorVisible()
	if len(m.Targets[m.Cursor].Children) == 0 {
		m.RunError = ""
		return
	}
	m.Targets[m.Cursor].Folded = folded
	action := "unfolded"
	if folded {
		action = "folded"
	}
	m.Notice = action + " " + m.Targets[m.Cursor].RelPath
	m.RunError = ""
}

func (m *Model) cancelSelectedOrFocused() {
	if m.selectedActiveCount() > 1 {
		m.ConfirmCancelSelected = true
		m.confirmCancelTargetIDs = m.selectedActiveTargetIDs()
		m.Notice = ""
		m.RunError = ""
		return
	}
	m.cancelSelectedOrFocusedImmediate()
}

func (m *Model) cancelSelectedOrFocusedImmediate() {
	cancelled := m.cancelSelectedActive()
	if cancelled == 0 && len(m.Targets) > 0 {
		m.ensureCursorVisible()
		if m.cancelTarget(m.Targets[m.Cursor]) {
			cancelled++
		}
	}
	m.setCancellationNotice(cancelled)
}

func (m *Model) cancelSelectedImmediate() {
	m.setCancellationNotice(m.cancelSelectedActive())
}

func (m *Model) cancelSelectedActive() int {
	return m.cancelTargetIDs(m.selectedActiveTargetIDs())
}

func (m Model) selectedActiveTargetIDs() []string {
	var ids []string
	for _, target := range m.Targets {
		if target.Selected && (m.Status[target.ID] == core.StatusRunning || m.Status[target.ID] == core.StatusQueued) {
			ids = append(ids, target.ID)
		}
	}
	return ids
}

func (m *Model) setCancellationNotice(cancelled int) {
	if cancelled > 0 {
		m.Notice = fmt.Sprintf("cancelled %d target(s)", cancelled)
		m.RunError = ""
	} else {
		m.Notice = "nothing running or queued to cancel"
	}
}

func (m *Model) cancelTarget(target core.Target) bool {
	return m.cancelTargetIDs([]string{target.ID}) == 1
}

func (m *Model) cancelTargetIDs(ids []string) int {
	if m.activeRun == nil || len(ids) == 0 {
		return 0
	}
	cancellation := m.activeRun.Cancel(runpkg.TargetIDs(ids...))
	for _, id := range cancellation.Accepted {
		m.Status[id] = core.StatusCancelled
	}
	return len(cancellation.Accepted)
}

func (m *Model) cancelAll() {
	if m.activeRun == nil {
		return
	}
	cancellation := m.activeRun.Cancel(runpkg.AllTargets())
	for _, id := range cancellation.Accepted {
		m.Status[id] = core.StatusCancelled
	}
	if len(cancellation.Accepted) > 0 {
		m.Notice = fmt.Sprintf("cancelled %d active target(s)", len(cancellation.Accepted))
	}
}

func (m Model) completionNotice() string {
	stats := m.statusCounts()
	notice := fmt.Sprintf("run complete: %d ok, %d failed, %d cancelled", stats[core.StatusSucceeded], stats[core.StatusFailed], stats[core.StatusCancelled])
	if stats[core.StatusFailed] > 0 {
		notice += m.th.Sym.Sep() + "press R to rerun failed"
	}
	return notice
}

func (m Model) hasActiveRuns() bool {
	if m.Running {
		return true
	}
	for _, status := range m.Status {
		if status == core.StatusRunning || status == core.StatusQueued {
			return true
		}
	}
	return false
}

func (m Model) activeCount() int {
	count := 0
	for _, status := range m.Status {
		if status == core.StatusRunning || status == core.StatusQueued {
			count++
		}
	}
	return count
}

func (m Model) selectedActiveCount() int {
	count := 0
	for _, target := range m.Targets {
		status := m.Status[target.ID]
		if target.Selected && (status == core.StatusRunning || status == core.StatusQueued) {
			count++
		}
	}
	return count
}

func (m Model) statusCount(want core.Status) int {
	count := 0
	for _, status := range m.Status {
		if status == want {
			count++
		}
	}
	return count
}

func (m Model) activeTargetSummary(width int) string {
	return m.statusTargetSummary(core.StatusRunning, width, core.StatusQueued)
}

func (m Model) selectedActiveTargetSummary(width int) string {
	names := make([]string, 0, len(m.Targets))
	for _, target := range m.Targets {
		status := m.Status[target.ID]
		if target.Selected && (status == core.StatusRunning || status == core.StatusQueued) {
			names = append(names, target.RelPath)
		}
	}
	if len(names) == 0 {
		return "none"
	}
	summary := strings.Join(names, ", ")
	if len(names) > 3 {
		summary = strings.Join(names[:3], ", ") + fmt.Sprintf(", +%d more", len(names)-3)
	}
	return m.th.Truncate(summary, width)
}

func (m Model) statusTargetSummary(status core.Status, width int, extra ...core.Status) string {
	names := make([]string, 0, len(m.Targets))
	statuses := append([]core.Status{status}, extra...)
	for _, target := range m.Targets {
		current := m.Status[target.ID]
		for _, candidate := range statuses {
			if current == candidate {
				names = append(names, target.RelPath)
				break
			}
		}
	}
	if len(names) == 0 {
		return "none"
	}
	summary := strings.Join(names, ", ")
	if len(names) > 3 {
		summary = strings.Join(names[:3], ", ") + fmt.Sprintf(", +%d more", len(names)-3)
	}
	return m.th.Truncate(summary, width)
}

func (m Model) failedCount() int {
	count := 0
	for _, status := range m.Status {
		if status == core.StatusFailed {
			count++
		}
	}
	return count
}

func (m Model) statusCounts() map[core.Status]int {
	counts := map[core.Status]int{
		core.StatusIdle:      0,
		core.StatusQueued:    0,
		core.StatusRunning:   0,
		core.StatusSucceeded: 0,
		core.StatusFailed:    0,
		core.StatusCancelled: 0,
		core.StatusSkipped:   0,
	}
	for _, target := range m.Targets {
		status := m.Status[target.ID]
		if status == "" {
			status = core.StatusIdle
		}
		counts[status]++
	}
	return counts
}

func (m Model) visible(target core.Target) bool {
	return m.visibleWithFilter(target, parseTargetFilter(m.Filter))
}

func (m Model) visibleWithFilter(target core.Target, filter targetFilter) bool {
	if m.targetMatchesFilters(target, filter) {
		return true
	}
	for _, candidate := range m.Targets {
		if candidate.ParentID == target.ID && m.visibleWithFilter(candidate, filter) {
			return true
		}
	}
	return false
}

func (m Model) targetMatchesFilters(target core.Target, filter targetFilter) bool {
	pathMatches := !filter.active() || filter.matches(target.RelPath)
	statusMatches := m.statusFilter == "" || m.Status[target.ID] == m.statusFilter
	return pathMatches && statusMatches
}

func (m *Model) moveCursor(delta int) {
	if len(m.Targets) == 0 {
		return
	}
	for next := m.Cursor + delta; next >= 0 && next < len(m.Targets); next += delta {
		if m.isVisibleTarget(m.Targets[next]) {
			m.setCursor(next)
			m.ensureDirectoryOffset()
			return
		}
	}
}

func (m *Model) moveFilterMatch(delta int) {
	indexes := m.matchingTargetIndexes()
	if len(indexes) == 0 {
		return
	}
	position := 0
	for i, targetIndex := range indexes {
		if targetIndex == m.Cursor {
			position = i
			break
		}
	}
	position += delta
	position = min(max(0, position), len(indexes)-1)
	m.setCursor(indexes[position])
	m.ensureDirectoryOffset()
}

func (m *Model) moveCursorToEdge(last bool) {
	indexes := m.visibleTargetIndexes()
	if len(indexes) == 0 {
		return
	}
	if last {
		m.setCursor(indexes[len(indexes)-1])
	} else {
		m.setCursor(indexes[0])
	}
	m.ensureDirectoryOffset()
}

func (m *Model) scrollPreview(delta int) {
	if m.outputSelection.active() {
		m.scrollOutputSelection(delta)
		return
	}
	m.syncOutputViewport()
	m.scrollPreparedOutput(delta)
}

func (m *Model) scrollPreparedOutput(delta int) {
	if delta < 0 {
		m.outputViewport.ScrollUp(-delta)
	} else {
		m.outputViewport.ScrollDown(delta)
	}
	m.LogFollow = false
}

func (m Model) outputMaxOffset() int {
	m.syncOutputViewport()
	m.outputViewport.GotoBottom()
	return m.outputViewport.YOffset()
}

func outputLines(output string) []string {
	output = strings.TrimRight(output, "\n")
	if output == "" {
		return nil
	}
	return strings.Split(output, "\n")
}

func outputLineCount(output string) int {
	output = strings.TrimRight(output, "\n")
	if output == "" {
		return 0
	}
	return strings.Count(output, "\n") + 1
}

func panelHeightForWindow(height int) int {
	if height < 20 {
		height = 20
	}
	return max(10, height-2)
}

func panelHeightForInput(height int, inputRows int) int {
	if height < 20 {
		height = 20
	}
	return max(10, height-4-max(1, inputRows))
}

func (m *Model) ensureCursorVisible() {
	if len(m.Targets) == 0 {
		m.setCursor(0)
		return
	}
	filter := parseTargetFilter(m.Filter)
	if m.hasActiveTargetFilter() && (m.Cursor < 0 || m.Cursor >= len(m.Targets) || !m.targetMatchesFilters(m.Targets[m.Cursor], filter)) {
		if indexes := m.matchingTargetIndexes(); len(indexes) > 0 {
			m.setCursor(indexes[0])
			m.ensureDirectoryOffset()
			return
		}
	}
	if m.Cursor < 0 || m.Cursor >= len(m.Targets) || !m.isVisibleTarget(m.Targets[m.Cursor]) {
		for i, target := range m.Targets {
			if m.isVisibleTarget(target) {
				m.setCursor(i)
				m.ensureDirectoryOffset()
				return
			}
		}
		m.setCursor(0)
	}
	m.ensureDirectoryOffset()
}

func (m *Model) ensureDirectoryOffset() {
	indexes := m.visibleTargetIndexes()
	if len(indexes) == 0 {
		m.DirectoryOffset = 0
		return
	}
	visiblePosition := 0
	found := false
	for position, targetIndex := range indexes {
		if targetIndex == m.Cursor {
			visiblePosition = position
			found = true
			break
		}
	}
	if !found {
		m.DirectoryOffset = 0
		return
	}
	limit := max(1, m.directoryViewportRows())
	if visiblePosition < m.DirectoryOffset {
		m.DirectoryOffset = visiblePosition
	}
	if visiblePosition >= m.DirectoryOffset+limit {
		m.DirectoryOffset = visiblePosition - limit + 1
	}
	maxOffset := max(0, len(indexes)-limit)
	if m.DirectoryOffset > maxOffset {
		m.DirectoryOffset = maxOffset
	}
	if m.DirectoryOffset < 0 {
		m.DirectoryOffset = 0
	}
}

func (m Model) directoryViewportRows() int {
	panelHeight, _, _ := m.panelDimensions(max(60, m.Width), m.Height)
	// Reserve the run-context row that returns when an overlay closes.
	// Offset updates under overlays must keep the cursor visible afterward.
	if m.hasOverlay() {
		panelHeight = max(10, panelHeight-1)
	}
	return max(1, (panelHeight-5)/m.changeRowHeight(m.directoryContentWidth()))
}

func (m Model) visibleTargetIndexes() []int {
	filter := parseTargetFilter(m.Filter)
	indexes := make([]int, 0, len(m.Targets))
	for i, target := range m.Targets {
		if m.isVisibleTargetWithFilter(target, filter) {
			indexes = append(indexes, i)
		}
	}
	return indexes
}

func (m Model) matchingTargetIndexes() []int {
	filter := parseTargetFilter(m.Filter)
	if !m.hasActiveTargetFilter() || filter.err != nil {
		return nil
	}
	indexes := make([]int, 0, len(m.Targets))
	for i, target := range m.Targets {
		if m.targetMatchesFilters(target, filter) {
			indexes = append(indexes, i)
		}
	}
	return indexes
}

func (m Model) filterMatchLabel() string {
	if !m.hasActiveTargetFilter() {
		return "match -"
	}
	indexes := m.matchingTargetIndexes()
	if len(indexes) == 0 {
		return "match 0/0"
	}
	for i, targetIndex := range indexes {
		if targetIndex == m.Cursor {
			return fmt.Sprintf("match %d/%d", i+1, len(indexes))
		}
	}
	return fmt.Sprintf("match -/%d", len(indexes))
}

func (m Model) isVisibleTarget(target core.Target) bool {
	return m.isVisibleTargetWithFilter(target, parseTargetFilter(m.Filter))
}

func (m Model) isVisibleTargetWithFilter(target core.Target, filter targetFilter) bool {
	if filter.active() || m.statusFilter != "" {
		return m.visibleWithFilter(target, filter)
	}
	return m.visibleWithFilter(target, filter) && !m.hiddenByFold(target)
}

func (m Model) hasActiveTargetFilter() bool {
	if m.statusFilter != "" {
		return true
	}
	if strings.HasPrefix(m.Filter, targetRegexFilterPrefix) {
		return strings.TrimPrefix(m.Filter, targetRegexFilterPrefix) != ""
	}
	return m.Filter != ""
}

func (m *Model) syncTargetFilterError() {
	filter := parseTargetFilter(m.Filter)
	if filter.err != nil {
		m.RunError = targetFilterErrorText(filter.err)
		return
	}
	m.clearTargetFilterError()
}

func (m *Model) clearTargetFilterError() {
	if strings.HasPrefix(m.RunError, "invalid regex:") {
		m.RunError = ""
	}
}

func targetFilterErrorText(err error) string {
	message := strings.TrimPrefix(err.Error(), "error parsing regexp: ")
	return "invalid regex: " + message
}
