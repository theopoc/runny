package tui

import (
	"fmt"
	"strings"

	"github.com/theopoc/runny/internal/core"
	"github.com/theopoc/runny/internal/history"
	"github.com/theopoc/runny/internal/tui/theme"
)

func historyHasChanges(targets []history.TargetEntry) bool {
	for _, target := range targets {
		if target.Changes.Detected {
			return true
		}
	}
	return false
}

func (m Model) appendHistoryChanges(rows []string, targets []history.TargetEntry, width, height int) []string {
	layoutModel := Model{th: m.th, Changes: map[string]core.ChangeSummary{}, Status: map[string]core.Status{}}
	for _, t := range targets {
		layoutModel.Changes[t.ID] = t.Changes
		layoutModel.Status[t.ID] = t.Status
	}
	c := changesLayout(width, layoutModel.changeWidth())
	gap := theme.Gap(theme.Space2)
	header := strings.Replace(layoutModel.changeTaskHeader(width), "DIRECTORY", "TARGET   ", 1)
	if c.status > 1 {
		header = strings.Replace(header, "STATUS     ", "STATUS/EXIT", 1)
	}
	rows = append(rows, m.th.Text.TitleRest.Render(header))
	rowHeight := layoutModel.changeRowHeight(width)
	remaining := max(1, (height-len(rows)-1)/rowHeight)
	position := clampHistoryIndex(m.HistoryTargetPos, len(targets))
	start := historyWindowStart(position, remaining, len(targets))
	for i := start; i < min(len(targets), start+remaining); i++ {
		target := targets[i]
		left := m.th.Fit(m.th.CursorPrefix(i == position)+m.highlightHistoryMatch(target.RelPath), c.left)
		status := m.historyTargetStatus(target.Status)
		if target.Status == core.StatusSucceeded || target.Status == core.StatusFailed {
			status = m.renderStatus(target.Status, fmt.Sprintf("%s/%d", m.statusView(target.Status).label, target.ExitCode))
		}
		if c.status == 1 {
			status = m.compactStatus(target.Status)
		}
		line := left + gap + m.th.Fit(status, c.status)
		if c.time > 0 {
			line += theme.Gap(theme.Space1) + m.th.FitLeft(formatHistoryDuration(target.Started, target.Ended), c.time)
		}
		text := changeText(target.Changes, target.Status)
		if !c.continued {
			line += gap + theme.PadLeft(m.styleChanges(text), c.changes)
		}
		targetRows := []string{line}
		if c.continued {
			for _, row := range wrappedChanges(text, width) {
				targetRows = append(targetRows, theme.Indent(m.styleChanges(strings.TrimSpace(row))))
			}
			for len(targetRows) < rowHeight {
				targetRows = append(targetRows, "")
			}
		}
		for _, row := range targetRows {
			rows = append(rows, m.th.ListRow(row, width, rowState(i == position)))
		}
	}
	if len(targets) > 0 && targets[position].Error != "" {
		rows = append(rows, m.th.ErrorMessage(m.th.Truncate(targets[position].Error, max(1, width-theme.Space2))))
	}
	return rows
}
