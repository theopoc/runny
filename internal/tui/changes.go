package tui

import (
	"fmt"
	"strings"

	"github.com/theopoc/runny/internal/core"
	"github.com/theopoc/runny/internal/tui/theme"
)

// changeUnknown marks a successful run whose change summary is unavailable.
const changeUnknown = "?"

func changeText(summary core.ChangeSummary, status core.Status) string {
	if status != core.StatusSucceeded {
		return ""
	}
	if !summary.Known || summary.Phase != "plan" && summary.Phase != "apply" {
		return changeUnknown
	}
	phase := "P"
	if summary.Phase == "apply" {
		phase = "A"
	}
	return fmt.Sprintf("%s +%d ~%d -%d", phase, summary.Add, summary.Change, summary.Destroy)
}

// styleChanges colors a change summary: additions, changes and deletions each
// take their semantic tone; the phase letter and unknown marker are muted.
func (m Model) styleChanges(text string) string {
	if text == changeUnknown {
		return m.th.Text.Muted.Render(m.th.Sym.Dash)
	}
	parts := strings.Fields(text)
	for i, part := range parts {
		switch part[0] {
		case '+':
			parts[i] = m.th.Tone(theme.ToneSuccess, true).Render(part)
		case '~':
			parts[i] = m.th.Tone(theme.ToneWarning, true).Render(part)
		case '-':
			parts[i] = m.th.Tone(theme.ToneError, true).Render(part)
		default:
			parts[i] = m.th.Text.Muted.Render(part)
		}
	}
	return strings.Join(parts, " ")
}

// compactStatus is the one-cell form of a status for narrow tables.
func (m Model) compactStatus(status core.Status) string {
	return m.renderStatus(status, m.statusView(status).symbol)
}

func (m Model) hasChanges() bool {
	for _, c := range m.Changes {
		if c.Detected {
			return true
		}
	}
	return false
}

func (m Model) changeWidth() int {
	width := changesMinColumnWidth
	for id, c := range m.Changes {
		width = max(width, len(changeText(c, m.Status[id])))
	}
	return width
}

type changeColumns struct {
	left, status, time, changes int
	continued                   bool
}

// Change table layout: the directory column keeps at least
// changesMinDirectoryWidth cells; below changesWrapWidth the change counters
// move to their own line.
const (
	changesMinColumnWidth    = 10
	changesMinDirectoryWidth = 14
	changesWrapWidth         = 10
)

func changesLayout(width, changesWidth int) changeColumns {
	c := changeColumns{status: targetStatusWidth, time: targetTimeWidth, changes: changesWidth}
	c.left = width - c.status - c.time - c.changes - (2*theme.Space2 + theme.Space1)
	if c.left < changesMinDirectoryWidth {
		c.time = 0
		c.left = width - c.status - c.changes - 2*theme.Space2
	}
	if c.left < changesMinDirectoryWidth {
		c.status = 1
		c.left = width - c.status - c.changes - 2*theme.Space2
	}
	if c.left < changesWrapWidth {
		c.continued = true
		c.status, c.time = targetStatusWidth, 0
		c.left = max(1, width-c.status-theme.Space2)
	}
	return c
}

// Continuations contain counters only; they do not introduce selectable units.
func wrappedChanges(text string, width int) []string {
	var rows []string
	indent := theme.Gap(theme.Space2)
	line := indent
	for _, token := range strings.Fields(text) {
		if len(line) > len(indent) && theme.Width(line)+1+len(token) > width {
			rows = append(rows, line)
			line = indent
		}
		if len(line) > len(indent) {
			line += " "
		}
		line += token
	}
	if len(line) > len(indent) {
		rows = append(rows, line)
	}
	return rows
}

func (m Model) changeRowHeight(width int) int {
	if !m.hasChanges() || !changesLayout(width, m.changeWidth()).continued {
		return 1
	}
	height := 2
	for id, c := range m.Changes {
		height = max(height, 1+len(wrappedChanges(changeText(c, m.Status[id]), width)))
	}
	return height
}

func (m Model) directoryContentWidth() int {
	width := max(theme.MinWidth, m.Width)
	_, left, _ := m.panelDimensions(width, m.Height)
	if m.Zoom || m.compactMode(width) {
		left = m.singlePanelWidth(width)
	}
	return max(1, left-theme.PanelChromeWidth)
}

func (m Model) changeTaskHeader(width int) string {
	c := changesLayout(width, m.changeWidth())
	gap := theme.Gap(theme.Space2)
	if c.continued {
		return m.th.Fit("DIRECTORY / CHANGES", c.left) + gap + theme.PadRight("STATUS", c.status)
	}
	line := m.th.Fit("DIRECTORY", c.left) + gap
	status := "STATUS"
	if c.status == 1 {
		status = "S"
	}
	line += theme.PadRight(status, c.status)
	if c.time > 0 {
		line += theme.Gap(theme.Space1) + theme.PadLeft("TIME", c.time)
	}
	return line + gap + theme.PadLeft("CHANGES", c.changes)
}

func (m Model) renderChangeTargetRow(left string, target core.Target, status core.Status, active bool, width int) string {
	c := changesLayout(width, m.changeWidth())
	gap := theme.Gap(theme.Space2)
	if active {
		left = m.th.ListRow(left, c.left+theme.Space2, theme.StateSelected)
	} else {
		left = m.th.Fit(left, c.left) + gap
	}
	statusText := m.renderRowStatus(status)
	if c.status == 1 {
		statusText = m.compactStatus(status)
	}
	line := left + statusText
	text := changeText(m.Changes[target.ID], status)
	if c.time > 0 {
		line += theme.Gap(theme.Space1) + m.renderRowTime(target.ID, status)
	}
	if !c.continued {
		line += gap + theme.PadLeft(m.styleChanges(text), c.changes)
	}
	rows := []string{line}
	if c.continued {
		for _, row := range wrappedChanges(text, width) {
			rows = append(rows, theme.Indent(m.styleChanges(strings.TrimSpace(row))))
		}
		for len(rows) < m.changeRowHeight(width) {
			rows = append(rows, "")
		}
	}
	return strings.Join(rows, "\n")
}
