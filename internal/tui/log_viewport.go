package tui

import (
	"strings"

	"charm.land/bubbles/v2/viewport"

	"github.com/theopoc/runny/internal/tui/theme"
)

func newLogViewport() viewport.Model {
	model := viewport.New()
	model.MouseWheelEnabled = false
	model.FillHeight = false
	model.SoftWrap = true
	return model
}

func (m Model) configuredOutputViewport(targetID string, width, height int) viewport.Model {
	cache := m.outputLayout
	if cache == nil {
		cache = &logLayoutCache{}
	}
	model := cache.configured(m.Logs[targetID], width, height, m.outputViewport.YOffset(), m.logLineStyle)
	if m.LogFollow {
		model.GotoBottom()
	}
	return model
}

func (m *Model) syncOutputViewport() {
	if m.Cursor < 0 || m.Cursor >= len(m.Targets) {
		m.outputViewport.SetContentLines(nil)
		m.outputViewport.SetYOffset(0)
		return
	}

	width, height := m.outputViewportDimensions()
	if m.outputLayout == nil {
		m.outputLayout = &logLayoutCache{}
	}
	m.outputViewport = m.outputLayout.configured(m.Logs[m.Targets[m.Cursor].ID], width, height, m.outputViewport.YOffset(), nil)
}

func (m Model) outputViewportDimensions() (width, height int) {
	windowWidth := m.Width
	if windowWidth == 0 {
		windowWidth = 80
	}
	windowHeight := m.Height
	if windowHeight == 0 {
		windowHeight = 20
	}
	panelHeight, _, rightWidth := m.panelDimensions(windowWidth, windowHeight)
	panelWidth := rightWidth
	if m.Zoom || m.compactMode(windowWidth) {
		panelWidth = m.singlePanelWidth(windowWidth)
	}
	return max(1, panelWidth-theme.PanelChromeWidth), max(1, panelHeight-outputChromeRows)
}

func (m Model) configuredHistoryLogViewport(width, height int) viewport.Model {
	cache := m.historyLogLayout
	if cache == nil {
		cache = &logLayoutCache{}
	}
	return cache.configured(m.HistoryLog, width, height, m.historyLogViewport.YOffset(), nil)
}

func (m *Model) syncHistoryLogViewport() {
	width, height := m.historyLogViewportDimensions()
	if m.historyLogLayout == nil {
		m.historyLogLayout = &logLayoutCache{}
	}
	m.historyLogViewport = m.historyLogLayout.configured(m.HistoryLog, width, height, m.historyLogViewport.YOffset(), nil)
}

func (m Model) historyLogViewportDimensions() (width, height int) {
	layout := m.historyLayout(m.windowSize())
	return max(1, layout.detailWidth-theme.PanelChromeWidth), layout.rows()
}

func viewportRows(model viewport.Model) []string {
	view := model.View()
	if view == "" {
		return nil
	}
	return strings.Split(view, "\n")
}
