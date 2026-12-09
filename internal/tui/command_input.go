package tui

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/theopoc/runny/internal/tui/theme"
)

type commandVisualCell struct {
	text     string
	width    int
	cursor   bool
	selected bool
}

func (m *Model) ensureCommandCursor() {
	m.commandLineEditor().ensure()
}

func (m *Model) moveCommandCursor(delta int, selecting bool) {
	m.commandLineEditor().move(delta, selecting)
}

func (m *Model) moveCommandCursorByWord(direction int, selecting bool) {
	m.commandLineEditor().moveByWord(direction, selecting)
}

func (m *Model) setCommandCursor(position int, selecting bool) {
	m.commandLineEditor().setCursor(position, selecting)
}

func (m *Model) moveCommandCursorToEnd() {
	m.commandLineEditor().moveToEnd()
}

func (m Model) commandSelectionRange() (int, int, bool) {
	return m.commandLineEditor().selectionRange()
}

func (m Model) hasCommandSelection() bool {
	_, _, ok := m.commandSelectionRange()
	return ok
}

func (m Model) selectedCommandText() string {
	return m.commandLineEditor().selectedText()
}

func (m *Model) deleteCommandSelection() bool {
	return m.commandLineEditor().deleteSelection()
}

func (m *Model) insertCommandText(value string) {
	m.commandLineEditor().insert(value)
	m.resetCommandHistoryNavigation()
}

func (m *Model) deleteCommandBackward() {
	m.commandLineEditor().deleteBackward()
	m.resetCommandHistoryNavigation()
}

func (m *Model) deleteCommandForward() {
	m.commandLineEditor().deleteForward()
	m.resetCommandHistoryNavigation()
}

func (m *Model) deleteCommandWordBackward() {
	m.commandLineEditor().deleteWordBackward()
	m.resetCommandHistoryNavigation()
}

func (m *Model) commandLineEditor() lineEditor {
	return newLineEditor(&m.Command, &m.commandCursor, &m.commandCursorValid, &m.commandSelection, &m.commandSelecting)
}

func (m *Model) filterLineEditor() lineEditor {
	return newLineEditor(&m.Filter, &m.filterCursor, &m.filterCursorValid, &m.filterSelection, &m.filterSelecting)
}

func (m Model) renderCommandInputValue(width int) string {
	editor := m.commandLineEditor()
	cursor := editor.cursorPosition()
	graphemes := splitGraphemes(m.Command)
	viewportStart, viewportEnd := lineEditorViewport(graphemes, cursor, width, cursor == len(graphemes))
	selectionStart, selectionEnd, selected := m.commandSelectionRange()
	return m.th.InputText(inputCells(graphemes, viewportStart, viewportEnd, cursor, selectionStart, selectionEnd, selected), false, false)
}

// inputCells builds the visible cells of a line editor, appending the cursor
// cell when the cursor sits after the last grapheme.
func inputCells(graphemes []string, start, end, cursor, selectionStart, selectionEnd int, selected bool) []theme.InputCell {
	cells := make([]theme.InputCell, 0, end-start+1)
	for i := start; i < end; i++ {
		cells = append(cells, theme.InputCell{
			Text:     graphemes[i],
			Cursor:   i == cursor,
			Selected: selected && i >= selectionStart && i < selectionEnd,
		})
	}
	if cursor == len(graphemes) {
		cells = append(cells, theme.InputCell{Text: " ", Cursor: true})
	}
	return cells
}

func (m Model) renderFilterInputValue(width int) string {
	editor := m.filterLineEditor()
	cursor := editor.cursorPosition()
	graphemes := splitGraphemes(m.Filter)
	reserveCursor := cursor == len(graphemes)
	contentWidth := max(1, width)
	start, end := 0, 0
	leftHidden, rightHidden := false, false
	// Hidden-text markers take room from the value, which can hide more text:
	// settle the viewport in at most three passes.
	for range 3 {
		start, end = lineEditorViewport(graphemes, cursor, contentWidth, reserveCursor)
		leftHidden = start > 0
		rightHidden = end < len(graphemes)
		markerWidth := 0
		if leftHidden {
			markerWidth += m.th.InputOverflowWidth()
		}
		if rightHidden {
			markerWidth += m.th.InputOverflowWidth()
		}
		nextWidth := max(1, width-markerWidth)
		if nextWidth == contentWidth {
			break
		}
		contentWidth = nextWidth
	}

	selectionStart, selectionEnd, selected := editor.selectionRange()
	return m.th.InputText(inputCells(graphemes, start, end, cursor, selectionStart, selectionEnd, selected), leftHidden, rightHidden)
}

func (m Model) renderWrappedCommandInput(width int, maxRows int) (rows []string, hiddenAbove bool, hiddenBelow bool) {
	width = max(1, width)
	maxRows = max(1, maxRows)
	editor := m.commandLineEditor()
	cursor := editor.cursorPosition()
	selectionStart, selectionEnd, selected := editor.selectionRange()

	graphemes := splitGraphemes(m.Command)
	cells := make([]commandVisualCell, 0, len(graphemes)+1)
	for index, text := range graphemes {
		cell := commandVisualCell{
			text:  text,
			width: max(0, ansi.StringWidth(text)),
		}
		cell.cursor = cursor == index
		cell.selected = selected && index >= selectionStart && index < selectionEnd
		cells = append(cells, cell)
	}
	if cursor == len(graphemes) {
		cells = append(cells, commandVisualCell{
			text:   " ",
			width:  1,
			cursor: true,
		})
	}

	visualRows := make([][]commandVisualCell, 1)
	rowWidths := []int{0}
	cursorRow := 0
	for _, cell := range cells {
		row := len(visualRows) - 1
		if rowWidths[row] > 0 && rowWidths[row]+cell.width > width {
			visualRows = append(visualRows, nil)
			rowWidths = append(rowWidths, 0)
			row++
		}
		visualRows[row] = append(visualRows[row], cell)
		rowWidths[row] += cell.width
		if cell.cursor {
			cursorRow = row
		}
	}

	start := 0
	if len(visualRows) > maxRows {
		start = max(0, cursorRow-maxRows/2)
		start = min(start, len(visualRows)-maxRows)
	}
	end := min(len(visualRows), start+maxRows)
	hiddenAbove = start > 0
	hiddenBelow = end < len(visualRows)
	rows = make([]string, 0, end-start)
	for _, visualRow := range visualRows[start:end] {
		rowCells := make([]theme.InputCell, 0, len(visualRow))
		for _, cell := range visualRow {
			rowCells = append(rowCells, theme.InputCell{Text: cell.text, Cursor: cell.cursor, Selected: cell.selected})
		}
		rows = append(rows, m.th.InputText(rowCells, false, false))
	}
	return rows, hiddenAbove, hiddenBelow
}

func lineEditorViewport(graphemes []string, cursor int, width int, reserveCursor bool) (int, int) {
	cursor = min(max(cursor, 0), len(graphemes))
	if width <= 0 {
		return cursor, cursor
	}
	remaining := width
	if reserveCursor {
		remaining--
	}
	remaining = max(0, remaining)
	start, end := cursor, cursor
	rightBudget := remaining / 2
	for end < len(graphemes) {
		cellWidth := max(0, ansi.StringWidth(graphemes[end]))
		if cellWidth > rightBudget {
			break
		}
		rightBudget -= cellWidth
		remaining -= cellWidth
		end++
	}
	for start > 0 {
		cellWidth := max(0, ansi.StringWidth(graphemes[start-1]))
		if cellWidth > remaining {
			break
		}
		remaining -= cellWidth
		start--
	}
	for end < len(graphemes) {
		cellWidth := max(0, ansi.StringWidth(graphemes[end]))
		if cellWidth > remaining {
			break
		}
		remaining -= cellWidth
		end++
	}
	return start, end
}
