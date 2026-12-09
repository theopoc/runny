package tui

import (
	"github.com/theopoc/runny/internal/core"
	"github.com/theopoc/runny/internal/tui/theme"
	"strconv"
)

// statusView is how one execution status is shown everywhere in the TUI: the
// task list, the status bar, history tables and the keymap legend.
type statusView struct {
	tone   theme.Tone
	strong bool
	symbol string
	label  string
}

func (m Model) statusView(status core.Status) statusView {
	sym := m.th.Sym
	switch status {
	case core.StatusQueued:
		return statusView{theme.ToneSubtle, false, sym.Queued, "queued"}
	case core.StatusRunning:
		return statusView{theme.ToneInfo, true, sym.Running, "running"}
	case core.StatusSucceeded:
		return statusView{theme.ToneSuccess, true, sym.Success, "ok"}
	case core.StatusFailed:
		return statusView{theme.ToneError, true, sym.Failure, "failed"}
	case core.StatusCancelled:
		return statusView{theme.ToneWarning, false, sym.Cancelled, "cancelled"}
	case core.StatusSkipped:
		return statusView{theme.ToneSubtle, false, sym.Skipped, "skipped"}
	case core.StatusIdle, "":
		return statusView{theme.ToneSubtle, false, sym.Idle, "idle"}
	default:
		return statusView{theme.ToneNeutral, false, "", string(status)}
	}
}

// statusLabel is the status as text; a running status animates its symbol.
func (m Model) statusLabel(status core.Status) string {
	view := m.statusView(status)
	if status == core.StatusRunning {
		view.symbol = m.th.Spinner(m.spinnerFrame)
	}
	if view.symbol == "" {
		return view.label
	}
	return view.symbol + " " + view.label
}

// renderStatus renders text in the tone of a status.
func (m Model) renderStatus(status core.Status, text string) string {
	view := m.statusView(status)
	return m.th.Tone(view.tone, view.strong).Render(text)
}

// statusMetric renders a status counter for the status bar.
func (m Model) statusMetric(status core.Status, count int, compact bool) string {
	view := m.statusView(status)
	text := view.symbol + strconv.Itoa(count)
	if !compact {
		text = view.symbol + " " + strconv.Itoa(count) + " " + view.label
	}
	return m.th.Tone(view.tone, view.strong).Render(text)
}
