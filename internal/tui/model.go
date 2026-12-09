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
		if !m.Running {
			return m, nil
		}
		m.spinnerFrame = (m.spinnerFrame + 1) % len(spinnerFrames)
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
	return m, tea.Batch(spinnerTick(), waitForRunEvent(m.lifecycleCtx, run))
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
	if width > 0 && width < 60 {
		return m.renderTooSmall(width, m.Height)
	}
	if width == 0 {
		width = 80
	}
	height := m.Height
	if height > 0 && height < 20 {
		return m.renderTooSmall(width, height)
	}
	if height == 0 {
		height = 20
	}
	panelHeight, leftWidth, rightWidth := m.panelDimensions(width, height)

	b.WriteString(m.renderPanelPrefix(width))
	panels := m.renderPanelArea(width, panelHeight, leftWidth, rightWidth)
	if m.ShowHistory && !m.ShowHelp {
		panels = subtleStyle.Render(ansi.Strip(panels))
	}
	if overlay := m.renderOverlay(width, panelHeight); overlay != "" {
		b.WriteString(placeOverlay(panels, overlay, width))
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
	rightStart := leftWidth + lipgloss.Width(panelSeparator)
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

	prefix := " command: "
	metadata := fmt.Sprintf("targets: %d/%d selected · mode: %s · workers: %s", selected, len(m.Targets), m.mode(), workers)
	if width < 100 {
		prefix = " cmd: "
		metadata = fmt.Sprintf("%d/%d selected · %s/%s", selected, len(m.Targets), m.mode(), workers)
	}
	separator := " · "
	commandWidth := max(1, width-lipgloss.Width(prefix)-lipgloss.Width(separator)-lipgloss.Width(metadata))
	command = truncateVisible(command, commandWidth)
	line := subtleStyle.Render(prefix) + commandDisplayStyle.Render(command) + subtleStyle.Render(separator+metadata)
	return padRightVisible(line, width)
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
	return joinPanels(left, right)
}

func (m Model) renderTooSmall(width int, height int) string {
	if width <= 0 {
		width = 40
	}
	if height <= 0 {
		height = 10
	}
	rows := []string{
		runnyBadgeStyle.Render("runny"),
		"terminal too small",
		fmt.Sprintf("need at least 60x20, got %dx%d", width, height),
		"resize terminal to continue",
	}
	lines := make([]string, 0, height)
	for i := 0; i < height; i++ {
		row := ""
		if i < len(rows) {
			row = rows[i]
		}
		lines = append(lines, padRightVisible(truncateVisible(" "+row, width), width))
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
		rows = m.paletteRows()
	case m.ShowOptions:
		return m.renderOptionsOverlay(width, height)
	case m.ConfirmRun:
		title = "Rerun failed"
		rows = []string{
			fmt.Sprintf("%d failed target(s) will run again.", m.confirmedRunTargetCount()),
			"command: " + truncateVisible(m.confirmedRunCommand(), 64),
			"targets: " + m.confirmedRunTargetSummary(64),
			"y/enter confirm   n/esc cancel",
		}
	case m.ConfirmCancelSelected:
		title = "Cancel selected"
		rows = []string{
			fmt.Sprintf("%d selected active target(s) will be cancelled.", m.selectedActiveCount()),
			"scope: selected running and queued targets only",
			"targets: " + m.selectedActiveTargetSummary(64),
			"y/enter confirm   n/esc cancel",
		}
	case m.ConfirmCancelAll:
		title = "Cancel all"
		rows = []string{
			fmt.Sprintf("%d active target(s) will be cancelled.", m.activeCount()),
			fmt.Sprintf("breakdown: %d running, %d queued", m.statusCount(core.StatusRunning), m.statusCount(core.StatusQueued)),
			"scope: running and queued targets only",
			"targets: " + m.activeTargetSummary(64),
			"y/enter confirm   n/esc cancel",
		}
	case m.ConfirmQuit:
		rows = []string{
			centerANSI(dangerTitleStyle.Render("Quit runny?"), ansi.StringWidth(m.renderQuitChoices())),
			m.renderQuitChoices(),
		}
		return renderDangerFittedFloatingBox(width, "", rows)
	case m.ShowCommand:
		return m.renderCommandOverlay(width, height)
	default:
		return ""
	}
	maxBoxHeight := height
	if len(rows)+2 <= height-4 {
		maxBoxHeight = height - 4
	}
	boxHeight := max(3, min(maxBoxHeight, len(rows)+2))
	return renderFloatingBox(width, title, clipOverlayRows(rows, boxHeight))
}

func (m Model) renderQuitChoices() string {
	yes := " Yes "
	no := " No "
	if m.ConfirmQuitYes {
		yes = dangerChoiceStyle.Render(yes)
		no = helpDescStyle.Render(no)
	} else {
		yes = helpDescStyle.Render(yes)
		no = dangerChoiceStyle.Render(no)
	}
	return "[" + yes + "]  [" + no + "]"
}

func (m Model) renderCommandOverlay(width int, height int) string {
	boxWidth := width * 90 / 100
	boxWidth = min(boxWidth, 120)
	if boxWidth < 52 {
		boxWidth = width
	}
	boxWidth = max(4, min(width, boxWidth))

	boxHeight := max(8, height*55/100)
	boxHeight = min(height, min(14, boxHeight))
	boxHeight = max(3, boxHeight)
	contentWidth := max(1, boxWidth-4)
	contentHeight := max(1, boxHeight-2)
	actionRow := max(0, contentHeight-1)
	inputRows := max(1, actionRow-1)
	rows, hiddenAbove, hiddenBelow := m.renderWrappedCommandInput(contentWidth, inputRows)
	title := "Run command"
	switch {
	case hiddenAbove && hiddenBelow:
		title += " ↕"
	case hiddenAbove:
		title += " ↑"
	case hiddenBelow:
		title += " ↓"
	}
	rows = rows[:min(len(rows), actionRow)]
	for len(rows) < actionRow {
		rows = append(rows, "")
	}
	rows = append(rows, subtleStyle.Render("enter run · esc cancel · ↑/↓ history"))
	return strings.Join(boxLines(boxWidth, boxHeight, title, rows, false), "\n")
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
	segments := []string{}
	if width < 100 && (m.RunError != "" || duration != "") {
		segments = []string{
			metricRunningStyle.Render(fmt.Sprintf("●%d", stats[core.StatusRunning])),
			metricQueuedStyle.Render(fmt.Sprintf("◌%d", stats[core.StatusQueued])),
			metricSuccessStyle.Render(fmt.Sprintf("✓%d", stats[core.StatusSucceeded])),
			metricFailedStyle.Render(fmt.Sprintf("×%d", stats[core.StatusFailed])),
		}
	} else {
		segments = []string{
			metricRunningStyle.Render(fmt.Sprintf("● %d running", stats[core.StatusRunning])),
			metricQueuedStyle.Render(fmt.Sprintf("◌ %d queued", stats[core.StatusQueued])),
			metricSuccessStyle.Render(fmt.Sprintf("✓ %d ok", stats[core.StatusSucceeded])),
			metricFailedStyle.Render(fmt.Sprintf("× %d failed", stats[core.StatusFailed])),
		}
	}
	left := " " + strings.Join(segments, subtleStyle.Render(" · "))
	if duration != "" {
		left += subtleStyle.Render(" · ") + noticeStyle.Render(duration)
	}

	message := ""
	if m.RunError != "" {
		message = errorBarStyle.Render("ERROR " + m.RunError)
	}
	if message != "" {
		left += subtleStyle.Render(" · ") + message
	}

	right := subtleStyle.Render("follow:" + ternary(m.LogFollow, "on", "off"))
	rightWidth := lipgloss.Width(right)
	if lipgloss.Width(left)+rightWidth+2 > width && message != "" {
		return padRightVisible(truncateVisible(left, width), width)
	}
	leftWidth := max(1, width-rightWidth-2)
	return padRightVisible(truncateVisible(left, leftWidth), leftWidth) + "  " + right
}

func (m Model) renderSubHeader(width int) string {
	if m.Focus != FocusFilter {
		return ""
	}
	return strings.Join(m.commandInputBoxLines(width), "\n")
}

func (m Model) commandInputBoxLines(width int) []string {
	titleText := "Filter"
	title := " " + commandInputTitleStyle.Render(titleText) + " "
	width = max(width, lipgloss.Width(title)+2)
	contentWidth := max(0, width-4)
	topFill := max(0, width-lipgloss.Width(title)-2)
	values := []string{m.renderFilterInputValue(contentWidth)}
	lines := []string{
		commandInputBorderStyle.Render("┌") + title + commandInputBorderStyle.Render(strings.Repeat("─", topFill)+"┐"),
	}
	for _, value := range values {
		value = padRightVisible(truncateVisible(value, contentWidth), contentWidth)
		lines = append(lines, commandInputBorderStyle.Render("│")+" "+value+" "+commandInputBorderStyle.Render("│"))
	}
	lines = append(lines, commandInputBorderStyle.Render("└"+strings.Repeat("─", max(0, width-2))+"┘"))
	return lines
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

func (m Model) focusedPathLabel() string {
	if m.Cursor < 0 || m.Cursor >= len(m.Targets) {
		return ""
	}
	path := strings.TrimSpace(m.Targets[m.Cursor].RelPath)
	if path == "" {
		return ""
	}
	return "path " + strings.ReplaceAll(path, "/", " › ")
}

func (m Model) mode() core.ExecutionMode {
	if m.Mode == "" {
		return core.ModeParallel
	}
	return m.Mode
}

func (m Model) renderDirectoryPanel(width int, height int) []string {
	rows := []string{panelTitleStyle.Render(m.taskHeader(width - 4))}
	visibleIndexes, offset, limit := m.visibleDirectoryRange(height)
	if len(visibleIndexes) > 0 {
		rows = append(rows, subtleStyle.Render(m.directoryScrollLabel(offset, limit, len(visibleIndexes))))
	}
	count := 0
	for _, targetIndex := range visibleIndexes[offset:] {
		if count >= limit {
			break
		}
		target := m.Targets[targetIndex]
		rows = append(rows, strings.Split(m.renderTargetRow(targetIndex, target, width-4), "\n")...)
		count++
	}
	if count == 0 {
		filter := parseTargetFilter(m.Filter)
		if !filter.active() && filter.err == nil && m.statusFilter == "" {
			rows = append(rows, sectionStyle.Render("No target directories found"))
			rows = append(rows, "  runny executes inside child directories of current cwd")
			rows = append(rows, "  create directories or run from a project root")
		} else if filter.err != nil {
			rows = append(rows, sectionStyle.Render("Invalid regex for /"+m.Filter))
			rows = append(rows, "  "+targetFilterErrorText(filter.err))
			rows = append(rows, "  edit query, ctrl+u clears filter, esc returns to tasks")
		} else if m.statusFilter != "" && !filter.active() {
			label := statusFilterLabel(m.statusFilter)
			rows = append(rows, sectionStyle.Render("No "+label+" targets"))
			rows = append(rows, "  press "+statusFilterKey(m.statusFilter)+" again or esc to clear the status filter")
		} else if m.statusFilter != "" {
			label := statusFilterLabel(m.statusFilter)
			rows = append(rows, sectionStyle.Render("No "+label+" targets matching /"+m.Filter))
			rows = append(rows, "  edit the path query or press esc to clear all filters")
		} else {
			rows = append(rows, sectionStyle.Render("No matches for /"+m.Filter))
			rows = append(rows, "  "+m.filterModeLabel()+" filter has no visible target")
			rows = append(rows, "  edit query, ctrl+u clears filter, esc returns to tasks")
		}
	}
	return boxLines(width, height, "Tasks", rows, m.Focus == FocusTargets)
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
		return m.changeTaskHeader(width)
	}
	left := "DIRECTORY"
	status := statusHeaderStyle.Render(padRightVisible("STATUS", targetStatusWidth))
	duration := statusHeaderStyle.Render(padLeftVisible("TIME", targetTimeWidth))
	return fixedTargetColumns(left, status, duration, width)
}

func (m Model) directoryScrollLabel(offset int, limit int, total int) string {
	end := min(total, offset+limit)
	markers := ""
	if offset > 0 {
		markers += "↑"
	}
	if end < total {
		markers += "↓"
	}
	if markers == "" {
		markers = "•"
	}
	label := fmt.Sprintf("showing %d-%d of %d %s", offset+1, end, total, markers)
	if m.hasChanges() {
		label += " · P plan / A apply"
	}
	if m.statusFilter != "" {
		label += " · filter: " + statusFilterLabel(m.statusFilter)
	}
	return label
}

func (m Model) renderTargetRow(index int, target core.Target, width int) string {
	active := index == m.Cursor
	status := m.Status[target.ID]
	partial := !target.Selected && m.targetHasSelectedDescendant(target)
	cursor := " "
	if active {
		cursor = "›"
	}
	selection := unselectedStyle.Render("[ ]")
	if target.Selected {
		selection = selectedStyle.Render("[●]")
	} else if partial {
		selection = sectionStyle.Render("[-]")
	}
	fold := treeDisclosureStyle.Render(m.foldSymbol(target))
	name := m.renderTargetName(target)
	statusText := m.renderRowStatus(status)
	timeText := m.renderRowTime(target.ID, status)
	if (active || target.Selected || partial) && m.Focus != FocusFilter {
		fold = m.foldSymbol(target)
		name = m.renderTargetNamePlain(target)
	}
	left := cursor + " " + selection + " " + fold + " " + name
	if m.hasChanges() {
		return m.renderChangeTargetRow(left, target, status, active, partial, width)
	}
	if active {
		return m.renderActiveTargetRow(left, target.ID, status, width)
	}
	row := fixedTargetColumns(left, statusText, timeText, width)
	if target.Selected {
		return rowSelectedStyle.Render(padRightVisible(row, width))
	}
	if partial {
		return rowPartialStyle.Render(padRightVisible(row, width))
	}
	if status == core.StatusRunning {
		return rowRunningStyle.Render(padRightVisible(row, width))
	}
	return row
}

const (
	targetStatusWidth  = 11
	targetTimeWidth    = 7
	targetDirectoryGap = 2
	targetTimeGap      = 1
)

func fixedTargetColumns(left string, status string, duration string, width int) string {
	if width < targetStatusWidth+targetTimeWidth+targetDirectoryGap+targetTimeGap+8 {
		return truncateVisible(left, width)
	}
	leftWidth := width - targetStatusWidth - targetTimeWidth - targetDirectoryGap - targetTimeGap
	left = padRightVisible(truncateVisible(left, leftWidth), leftWidth)
	return left + strings.Repeat(" ", targetDirectoryGap) + status + strings.Repeat(" ", targetTimeGap) + duration
}

func (m Model) renderActiveTargetRow(left string, targetID string, status core.Status, width int) string {
	if width < targetStatusWidth+targetTimeWidth+targetDirectoryGap+targetTimeGap+8 {
		return rowActiveStyle.Render(padRightVisible(truncateVisible(left, width), width))
	}
	leftWidth := width - targetStatusWidth - targetTimeWidth - targetDirectoryGap - targetTimeGap
	leftSegment := padRightVisible(truncateVisible(left, leftWidth), leftWidth) + strings.Repeat(" ", targetDirectoryGap)
	return rowActiveStyle.Render(leftSegment) + m.renderRowStatus(status) + strings.Repeat(" ", targetTimeGap) + m.renderRowTime(targetID, status)
}

func targetRowInlineStyle(style lipgloss.Style, status core.Status) lipgloss.Style {
	return style
}

func (m Model) foldSymbol(target core.Target) string {
	if len(target.Children) > 0 && target.Folded && !m.hasActiveTargetFilter() {
		return "▸"
	}
	if len(target.Children) > 0 {
		return "▾"
	}
	return " "
}

func (m Model) renderRowStatus(status core.Status) string {
	label := truncateVisible(m.statusLabel(status), targetStatusWidth)
	label = padRightVisible(label, targetStatusWidth)
	if style, ok := statusStyles[status]; ok {
		style = targetRowInlineStyle(style, status)
		return style.Render(label)
	}
	return label
}

func (m Model) renderRowTime(targetID string, status core.Status) string {
	label := truncateVisible(m.targetDuration(targetID, status), targetTimeWidth)
	label = padLeftVisible(label, targetTimeWidth)
	if style, ok := statusStyles[status]; ok {
		style = targetRowInlineStyle(style, status)
		return style.Render(label)
	}
	return label
}

func (m Model) targetDuration(targetID string, status core.Status) string {
	started := m.TargetStarted[targetID]
	if started.IsZero() {
		return "—"
	}
	ended := m.TargetEnded[targetID]
	if ended.IsZero() {
		if status != core.StatusRunning {
			return "—"
		}
		if m.now == nil {
			ended = time.Now()
		} else {
			ended = m.now()
		}
	}
	duration := formatExecutionDuration(started, ended)
	if duration == "-" {
		return "—"
	}
	return duration
}

func (m Model) renderTargetName(target core.Target) string {
	guide := m.treeGuide(target)
	name := targetName(target)
	if target.Name != "" {
		name = target.Name
	}
	return guide + m.renderTargetDisplayNameForPath(name, strings.Trim(target.RelPath, "/"))
}

func (m Model) renderTargetNamePlain(target core.Target) string {
	name := targetName(target)
	if target.Name != "" {
		name = target.Name
	}
	return m.treeGuidePlain(target) + name
}

func (m Model) treeGuide(target core.Target) string {
	return m.treeGuidePlain(target)
}

func (m Model) treeGuidePlain(target core.Target) string {
	if target.Depth <= 1 || target.ParentID == "" {
		return ""
	}
	return strings.Repeat("  ", target.Depth-1)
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
			ranges := visibleMatchRanges(name, path, filter.matchRanges(path))
			return folderNameStyle.Render(highlightMatchRanges(name, ranges))
		}
		return folderNameStyle.Render(m.highlightMatch(name))
	}
	parent, base := splitTargetPath(name)
	if parent == "" {
		return folderNameStyle.Render(base)
	}
	return folderPathStyle.Render(parent+"/") + folderNameStyle.Render(base)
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
	if len(m.Targets) > 0 && m.Cursor >= 0 && m.Cursor < len(m.Targets) {
		target := m.Targets[m.Cursor]
		if m.outputSelection.active() && m.outputSelection.targetID == target.ID {
			lines = append(lines, m.renderSelectedOutputRows(max(1, width-4), max(1, height-2))...)
			selectionStatus := "SELECT"
			if m.outputSelection.pendingLive > 0 {
				selectionStatus += fmt.Sprintf(" · +%d live", m.outputSelection.pendingLive)
			}
			title = fmt.Sprintf("Output — %s [%s] · %s · %d lines", target.RelPath, outputStatusLabel(m.Status[target.ID]), selectionStatus, outputLineCount(m.outputSelection.snapshot))
		} else {
			lines = append(lines, m.renderOutputLines(target.ID, max(1, width-4), max(1, height-2))...)
			title = fmt.Sprintf(
				"Output — %s [%s] · follow:%s · %d lines",
				target.RelPath,
				outputStatusLabel(m.Status[target.ID]),
				ternary(m.LogFollow, "on", "off"),
				m.cachedOutputLineCount(target.ID),
			)
		}
	}
	panel := boxLines(width, height, title, lines, m.Focus == FocusLogs)
	if toast := m.renderCopyToast(width); len(toast) > 0 {
		panel = placeBottomRightRows(panel, toast, 2, 1)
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

func (m Model) previewCommandText() string {
	command := strings.TrimSpace(m.Command)
	if command == "" {
		return subtleStyle.Render("(not set)")
	}
	return command
}

func (m Model) previewCommandLine(target core.Target) string {
	command := strings.TrimSpace(m.Command)
	if command == "" {
		return subtleStyle.Render("--:--:--  (not set)")
	}
	started := m.TargetStarted[target.ID]
	if started.IsZero() {
		return commandDisplayStyle.Render(" --:--:--  " + command + " ")
	}
	return commandDisplayStyle.Render(" " + started.Format("15:04:05") + "  " + command + " ")
}

func (m Model) previewNextAction(target core.Target, status core.Status, width int) string {
	if strings.TrimSpace(m.Command) == "" {
		return ": run command   ? keymap"
	}
	switch status {
	case core.StatusQueued, core.StatusRunning:
		if width < 30 {
			return "del/x target  ctrl+c quit"
		}
		return "del/x target   ctrl+c confirm quit"
	case core.StatusFailed:
		return "R rerun failed   enter run selected"
	}
	if target.Selected {
		return "enter run selected   space deselect"
	}
	return "space select   a " + m.bulkSelectionLabel()
}

func (m Model) outputRangeLabel(targetID string, height int) string {
	output := strings.Split(strings.TrimRight(m.Logs[targetID], "\n"), "\n")
	if len(output) == 1 && output[0] == "" {
		return "(empty)"
	}
	visible := max(1, height-14)
	offset := m.previewOutputOffset(len(output), visible)
	end := min(len(output), offset+visible)
	markers := ""
	if offset > 0 {
		markers += "↑"
	}
	if end < len(output) {
		markers += "↓"
	}
	if markers == "" {
		markers = "•"
	}
	mode := "manual"
	if m.LogFollow {
		mode = "tail"
	}
	return fmt.Sprintf("(%d-%d/%d %s %s)", offset+1, end, len(output), mode, markers)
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

func (m Model) previewOutputOffset(total int, visible int) int {
	model := m.outputViewport
	model.SetHeight(max(1, visible))
	model.SetContentLines(make([]string, max(0, total)))
	if m.LogFollow {
		model.GotoBottom()
	}
	return model.YOffset()
}

func (m Model) previewScrollLabel(targetID string, height int) string {
	output := strings.Split(strings.TrimRight(m.Logs[targetID], "\n"), "\n")
	if len(output) == 1 && output[0] == "" {
		output = nil
	}
	if len(output) == 0 {
		if m.LogFollow {
			return "tail"
		}
		return "manual"
	}
	visible := max(1, height-14)
	offset := m.previewOutputOffset(len(output), visible)
	maxOffset := max(0, len(output)-visible)
	return fmt.Sprintf("%d/%d %s", offset+1, maxOffset+1, ternary(m.LogFollow, "tail", "manual"))
}

func (m Model) styleLogLine(line string) string {
	return m.logStyle(line).Render(line)
}

func (m Model) logStyle(line string) lipgloss.Style {
	if logLineIsError(line) {
		return logErrorStyle
	}
	return logInfoStyle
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
			hints = []string{"+/- adjust", "a auto", "up/down choose", "left/right category", "esc/O close"}
			if width < 70 {
				hints = []string{"+/- adjust", "a auto", "up/down choose", "esc close"}
			}
		} else {
			hints = []string{"space/enter toggle", "left/right category", "up/down choose", "esc/O close", "? help"}
			if width < 70 {
				hints = []string{"space toggle", "right next", "esc close", "? help"}
			}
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
			hints = []string{"enter run", "esc cancel", "up/down history", "ctrl+u clear", "? help", "ctrl+c quit"}
			if width < 100 {
				hints = []string{"enter run", "esc cancel", "up/down history", "? help"}
			}
			if width < 70 {
				hints = []string{"enter run", "esc cancel", "? help"}
			}
		case FocusFilter:
			hints = []string{"type fuzzy", "' exact", "re: regex", "left/right edit", "up/down history", "ctrl+u clear", "enter/esc tasks", "? help"}
			if width < 100 {
				hints = []string{"type fuzzy", "left/right edit", "up/down history", "ctrl+u clear", "enter/esc", "? help"}
			}
			if width < 70 {
				hints = []string{"left/right edit", "up/down hist", "esc", "? help"}
			}
		case FocusLogs:
			if m.outputSelection.active() {
				hints = []string{"SELECT", "y copy", "esc clear", "pgup/pgdn scroll", "tab tasks", "? help"}
			} else {
				hints = []string{"y copy all", "pgup/pgdn scroll", "f follow", "tab tasks", "? help", "q quit"}
			}
		default:
			fullHints := []string{": command", "space select", "f/r/o status", "O options", "x cancel", "tab output", "? help", "q quit"}
			if m.hasActiveTargetFilter() {
				fullHints[2] = "esc clear filter"
			}
			hints = fullHints
			if footerHintContentWidth(fullHints) > width {
				hints = []string{": cmd", "space sel", "f/r/o stat", "O opts", "tab pane", "? help", "q quit"}
				if m.hasActiveTargetFilter() {
					hints[2] = "esc clear"
				}
			}
			if width < 70 {
				hints = []string{"space sel", "f/r/o", "O op", "tab out", "? help", "q quit"}
				if m.hasActiveTargetFilter() {
					hints[1] = "esc clear"
				}
			}
			if !m.hasActiveRuns() && m.failedCount() > 0 {
				hints = append([]string{"R failed"}, hints...)
			}
		}
	}
	return renderFooterHintGrid(hints, width, 1)
}

type footerHint struct {
	key   string
	label string
}

func renderFooterHintGrid(rawHints []string, width int, rows int) string {
	if rows <= 0 {
		rows = 1
	}
	hints := make([]footerHint, 0, len(rawHints))
	for _, hint := range rawHints {
		hints = append(hints, parseFooterHint(hint))
	}
	if len(hints) == 0 {
		return strings.Repeat(" ", width)
	}
	columns := (len(hints) + rows - 1) / rows
	lines := make([]string, 0, rows)
	for row := 0; row < rows; row++ {
		cells := make([]footerHint, 0, columns)
		for column := 0; column < columns; column++ {
			index := column*rows + row
			if index >= len(hints) {
				continue
			}
			cells = append(cells, hints[index])
		}
		lines = append(lines, styleFooterHintCells(cells, width))
	}
	return strings.Join(lines, "\n")
}

func footerHintContentWidth(rawHints []string) int {
	cells := make([]footerHint, 0, len(rawHints))
	for _, hint := range rawHints {
		cells = append(cells, parseFooterHint(hint))
	}
	return footerHintCellsWidth(cells)
}

func footerHintCellsWidth(cells []footerHint) int {
	width := 1
	for i, cell := range cells {
		if i > 0 {
			width += 2
		}
		if cell.key != "" {
			width += lipgloss.Width(footerShortcutToken(cell.key))
			if cell.label != "" {
				width++
			}
		}
		width += lipgloss.Width(cell.label)
	}
	return width
}

func parseFooterHint(hint string) footerHint {
	if hint == "SELECT" {
		return footerHint{label: hint}
	}
	key, label, ok := strings.Cut(hint, " ")
	if !ok {
		return footerHint{key: hint}
	}
	if key == "no" {
		return footerHint{label: titleFooterLabel(hint)}
	}
	return footerHint{key: key, label: titleFooterLabel(label)}
}

func titleFooterLabel(label string) string {
	if label == "" {
		return label
	}
	return strings.ToUpper(label[:1]) + label[1:]
}

func styleFooterHintCells(cells []footerHint, width int) string {
	if len(cells) == 0 {
		return strings.Repeat(" ", width)
	}
	if noColorEnabled() {
		return plainFooterHintCells(cells, width)
	}
	labelWidths := fitFooterLabelWidths(cells, width)
	var b strings.Builder
	labelStyle := ansiForegroundHex(footerLabelHex)
	shortcutStyle := ansiForegroundHex(footerShortcutHex)
	b.WriteString(labelStyle)
	b.WriteByte(' ')
	for i, cell := range cells {
		if i > 0 {
			b.WriteString("  ")
		}
		if cell.key != "" {
			b.WriteString(shortcutStyle)
			b.WriteString("\x1b[1m")
			b.WriteString(footerShortcutToken(cell.key))
			b.WriteString("\x1b[22m")
		}
		label := truncateVisible(cell.label, labelWidths[i])
		if label != "" {
			if cell.key != "" {
				b.WriteByte(' ')
			}
			b.WriteString(labelStyle)
			b.WriteString(label)
		}
	}
	missing := width - lipgloss.Width(stripANSIForWidth(b.String()))
	if missing > 0 {
		b.WriteString(strings.Repeat(" ", missing))
	}
	b.WriteString("\x1b[0m")
	return b.String()
}

func plainFooterHintCells(cells []footerHint, width int) string {
	labelWidths := fitFooterLabelWidths(cells, width)
	var b strings.Builder
	b.WriteByte(' ')
	for i, cell := range cells {
		if i > 0 {
			b.WriteString("  ")
		}
		if cell.key != "" {
			b.WriteString(footerShortcutToken(cell.key))
		}
		label := truncateVisible(cell.label, labelWidths[i])
		if label != "" {
			if cell.key != "" {
				b.WriteByte(' ')
			}
			b.WriteString(label)
		}
	}
	return padRightVisible(truncateVisible(b.String(), width), width)
}

func footerShortcutToken(key string) string {
	return "[" + key + "]"
}

func fitFooterLabelWidths(cells []footerHint, width int) []int {
	labelWidths := make([]int, len(cells))
	fixedWidth := 1 + max(0, len(cells)-1)*2
	totalLabelWidth := 0
	for i, cell := range cells {
		if cell.key != "" {
			fixedWidth += lipgloss.Width(footerShortcutToken(cell.key))
			if cell.label != "" {
				fixedWidth++
			}
		}
		labelWidths[i] = lipgloss.Width(cell.label)
		totalLabelWidth += labelWidths[i]
	}
	availableLabelWidth := max(0, width-fixedWidth)
	for totalLabelWidth > availableLabelWidth {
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
		totalLabelWidth--
	}
	return labelWidths
}

func stripANSIForWidth(value string) string {
	var b strings.Builder
	inEscape := false
	for i := 0; i < len(value); i++ {
		char := value[i]
		if inEscape {
			if (char >= 'A' && char <= 'Z') || (char >= 'a' && char <= 'z') {
				inEscape = false
			}
			continue
		}
		if char == '\x1b' {
			inEscape = true
			continue
		}
		b.WriteByte(char)
	}
	return b.String()
}

func (m Model) compactMode(width int) bool {
	return width < 100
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
		return highlightMatchRanges(value, filter.matchRanges(value))
	}
	index := indexFold(value, filter.query)
	if index < 0 {
		if filter.mode == targetFilterModeExact {
			return value
		}
		return highlightFuzzyMatch(value, filter.query)
	}
	before := value[:index]
	match := value[index : index+len(filter.query)]
	after := value[index+len(filter.query):]
	return before + matchStyle.Render(match) + after
}

func highlightMatchRanges(value string, ranges []filterMatchRange) string {
	if len(ranges) == 0 {
		return value
	}
	var b strings.Builder
	last := 0
	for _, match := range ranges {
		b.WriteString(value[last:match.start])
		b.WriteString(matchStyle.Render(value[match.start:match.end]))
		last = match.end
	}
	b.WriteString(value[last:])
	return b.String()
}

func highlightFuzzyMatch(value string, query string) string {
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
			b.WriteString(matchStyle.Render(string(r)))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (m Model) focusName() string {
	switch m.Focus {
	case FocusCommand:
		return "command"
	case FocusFilter:
		return "filter"
	case FocusLogs:
		return "output"
	default:
		return "tasks"
	}
}

func (m Model) statusLabel(status core.Status) string {
	if status == "" {
		status = core.StatusIdle
	}
	switch status {
	case core.StatusIdle:
		return "○ idle"
	case core.StatusQueued:
		return "◌ queued"
	case core.StatusRunning:
		return spinnerFrame(m.spinnerFrame) + " running"
	case core.StatusSucceeded:
		return "✓ ok"
	case core.StatusFailed:
		return "✕ failed"
	case core.StatusCancelled:
		return "– cancelled"
	case core.StatusSkipped:
		return "○ skipped"
	default:
		return string(status)
	}
}

func (m Model) helpRows(width ...int) []string {
	columns := 3
	if len(width) > 0 && width[0] < 96 {
		columns = 2
	}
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
				{"up/down · j/k", "move"}, {"n/N", "next/prev match"}, {"g/G", "first/last"},
				{"space", "toggle select tree"}, {"a", m.bulkSelectionLabel()}, {"f/r/o", "failed/running/ok"},
				{"left/right · h/l", "fold/unfold"}, {"enter", "run selected"}, {"del/x", "cancel selected"},
			},
		},
		{
			id:    "runs",
			title: "Runs and status",
			bindings: []helpBinding{
				{"R", "rerun failed"}, {"spinner", "running"}, {"◌", "queued"}, {"✓", "ok"},
				{"✕", "failed"}, {"–", "cancelled"},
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
		rows = append(rows, sectionStyle.Render(section.title))
		rows = append(rows, formatHelpBindings(section.bindings, columns)...)
	}
	return rows
}

func formatHelpBindings(bindings []helpBinding, columns int) []string {
	if columns < 1 {
		columns = 1
	}
	rows := make([]string, 0, (len(bindings)+columns-1)/columns)
	cellWidth := 28
	for i := 0; i < len(bindings); i += columns {
		cells := make([]string, 0, columns)
		for j := 0; j < columns && i+j < len(bindings); j++ {
			binding := bindings[i+j]
			cell := helpKeyStyle.Render(binding.key) + " " + helpDescStyle.Render(binding.description)
			cells = append(cells, padRightVisible(cell, cellWidth))
		}
		rows = append(rows, "  "+strings.Join(cells, " "))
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

func (m Model) paletteRows() []string {
	input := m.Palette
	if input == "" {
		input = "<type command>"
	}
	matches := m.filteredPaletteCommands()
	helpText := "0 matches   ctrl+u clear   esc close"
	if len(matches) > 0 {
		selected := matches[min(m.PalettePos, len(matches)-1)].Name
		if strings.Contains(selected, " ") {
			selected = "command"
		}
		helpText = fmt.Sprintf("%d fuzzy match(es)   enter %s   esc close   ↑↓ choose", len(matches), selected)
	}
	rows := []string{commandPromptStyle.Render(" : " + input + " ")}
	panelHeight, _, _ := m.panelDimensions(max(60, m.Width), m.Height)
	compact := m.Height > 0 && panelHeight-2 < len(matches)+3
	if !compact {
		rows = append(rows, subtleStyle.Render(helpText), "")
	}
	if len(matches) == 0 {
		return append(rows, "  no commands; backspace or ctrl+u to edit")
	}
	for i, command := range matches {
		prefix := "  "
		if i == m.PalettePos {
			prefix = "› "
		}
		name := m.highlightPaletteMatch(command.Name)
		description := m.highlightPaletteMatch(command.Description)
		line := prefix + padRightVisible(name, 16) + description
		if i == m.PalettePos {
			line = paletteActiveStyle.Render(padRightVisible(line, 72))
		}
		rows = append(rows, line)
	}
	return rows
}

func (m Model) highlightPaletteMatch(value string) string {
	query := strings.TrimSpace(m.Palette)
	if query == "" {
		return value
	}
	query, exact := filterQuery(query)
	if query == "" {
		return value
	}
	index := indexFold(value, query)
	if index >= 0 {
		before := value[:index]
		match := value[index : index+len(query)]
		after := value[index+len(query):]
		return before + matchStyle.Render(match) + after
	}
	if exact {
		return value
	}
	return highlightFuzzyMatch(value, query)
}

func (m Model) highlightHistoryMatch(value string) string {
	query := strings.TrimSpace(m.HistoryFilter)
	if query == "" {
		return value
	}
	query, exact := filterQuery(query)
	if query == "" {
		return value
	}
	index := indexFold(value, query)
	if index >= 0 {
		before := value[:index]
		match := value[index : index+len(query)]
		after := value[index+len(query):]
		return before + matchStyle.Render(match) + after
	}
	if exact {
		return value
	}
	return highlightFuzzyMatch(value, query)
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
		notice += " · press R to rerun failed"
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
	return truncateVisible(summary, width)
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
	return truncateVisible(summary, width)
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
