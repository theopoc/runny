package tui

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/theopoc/runny/internal/tui/theme"
)

type clipboardStatus uint8

const (
	clipboardNone clipboardStatus = iota
	clipboardConfirmed
	clipboardSent
	clipboardFailed
	clipboardEmpty
)

type clipboardResultMsg struct {
	status clipboardStatus
	err    error
}

type clipboardOSCMsg struct {
	text string
}

type clipboardCopyFunc func(context.Context, string) tea.Msg

type clipboardRuntime struct {
	goos     string
	getenv   func(string) string
	lookPath func(string) (string, error)
	run      func(context.Context, string, []string, string) error
}

func defaultClipboardRuntime() clipboardRuntime {
	return clipboardRuntime{
		goos:     runtime.GOOS,
		getenv:   os.Getenv,
		lookPath: exec.LookPath,
		run: func(ctx context.Context, path string, args []string, input string) error {
			command := exec.CommandContext(ctx, path, args...)
			command.Stdin = bytes.NewBufferString(input)
			var stderr bytes.Buffer
			command.Stderr = &stderr
			if err := command.Run(); err != nil {
				if detail := stderr.String(); detail != "" {
					return fmt.Errorf("%s: %w", detail, err)
				}
				return err
			}
			return nil
		},
	}
}

func copyToSystemClipboard(ctx context.Context, text string, system clipboardRuntime) tea.Msg {
	if system.getenv("TMUX") != "" {
		path, err := system.lookPath("tmux")
		if err != nil {
			return clipboardResultMsg{status: clipboardFailed, err: err}
		}
		err = system.run(ctx, path, []string{"load-buffer", "-w", "-"}, text)
		if err != nil {
			return clipboardResultMsg{status: clipboardFailed, err: err}
		}
		return clipboardResultMsg{status: clipboardSent}
	}
	if system.getenv("SSH_CONNECTION") != "" || system.getenv("SSH_CLIENT") != "" || system.getenv("SSH_TTY") != "" {
		return clipboardOSCMsg{text: text}
	}

	for _, candidate := range nativeClipboardCandidates(system.goos, system.getenv("WAYLAND_DISPLAY") != "") {
		path, err := system.lookPath(candidate.name)
		if err != nil {
			continue
		}
		if err := system.run(ctx, path, candidate.args, text); err != nil {
			return clipboardResultMsg{status: clipboardFailed, err: err}
		}
		return clipboardResultMsg{status: clipboardConfirmed}
	}
	return clipboardOSCMsg{text: text}
}

type clipboardCandidate struct {
	name string
	args []string
}

func nativeClipboardCandidates(goos string, wayland bool) []clipboardCandidate {
	switch goos {
	case "darwin":
		return []clipboardCandidate{{name: "pbcopy"}}
	case "windows":
		return []clipboardCandidate{{name: "clip.exe"}}
	case "linux":
		candidates := make([]clipboardCandidate, 0, 3)
		if wayland {
			candidates = append(candidates, clipboardCandidate{name: "wl-copy"})
		}
		return append(candidates,
			clipboardCandidate{name: "xclip", args: []string{"-selection", "clipboard"}},
			clipboardCandidate{name: "xsel", args: []string{"--clipboard", "--input"}},
		)
	default:
		return nil
	}
}

type copyToast struct {
	status     clipboardStatus
	generation uint64
}

func (t copyToast) visible() bool {
	return t.status != clipboardNone
}

type dismissCopyToastMsg struct {
	generation uint64
}

const copyToastDuration = 2500 * time.Millisecond

func copyToastTimer(generation uint64) tea.Cmd {
	return tea.Tick(copyToastDuration, func(time.Time) tea.Msg {
		return dismissCopyToastMsg{generation: generation}
	})
}

func (m *Model) showCopyToast(status clipboardStatus) tea.Cmd {
	m.copyToast.generation++
	m.copyToast.status = status
	return copyToastTimer(m.copyToast.generation)
}

func (m Model) copyCurrentOutput() (tea.Model, tea.Cmd) {
	if m.Cursor < 0 || m.Cursor >= len(m.Targets) {
		return m, m.showCopyToast(clipboardEmpty)
	}
	targetID := m.Targets[m.Cursor].ID
	text := ""
	if m.outputSelection.active() && m.outputSelection.targetID == targetID {
		text = m.outputSelection.text()
		m.clearOutputSelection()
	} else {
		text = normalizeOutputText(m.Logs[targetID], m.liveLogTruncated[targetID])
	}
	if text == "" {
		return m, m.showCopyToast(clipboardEmpty)
	}
	copyClipboard := m.clipboardCopy
	ctx := m.lifecycleCtx
	return m, func() tea.Msg {
		return copyClipboard(ctx, text)
	}
}

func (m Model) renderCopyToast(panelWidth int) []string {
	if !m.copyToast.visible() {
		return nil
	}
	tone, symbol, label := m.copyToastPresentation(m.copyToast.status, panelWidth < 50)
	return m.th.Toast(tone, symbol, label, panelWidth-theme.PanelChromeWidth)
}

func (m Model) copyToastPresentation(status clipboardStatus, narrow bool) (theme.Tone, string, string) {
	sym := m.th.Sym
	switch status {
	case clipboardConfirmed:
		if narrow {
			return theme.ToneSuccess, sym.Success, "Copied"
		}
		return theme.ToneSuccess, sym.Success, "Copied to clipboard"
	case clipboardSent:
		if narrow {
			return theme.ToneInfo, sym.Sent, "Copy sent"
		}
		return theme.ToneInfo, sym.Sent, "Copy request sent"
	case clipboardEmpty:
		if narrow {
			return theme.ToneError, sym.Warning, "Nothing"
		}
		return theme.ToneError, sym.Warning, "Nothing to copy"
	default:
		return theme.ToneError, sym.Failure, "Copy failed"
	}
}

func (m Model) copyToastContains(x, y int) bool {
	if !m.copyToast.visible() {
		return false
	}
	rect, ok := m.outputContentRect()
	if !ok {
		return false
	}
	toast := m.renderCopyToast(rect.width + 4)
	if len(toast) == 0 {
		return false
	}
	toastWidth := ansi.StringWidth(toast[0])
	toastX := rect.x + rect.width - toastWidth
	toastY := rect.y + rect.height - len(toast)
	return x >= toastX && x < toastX+toastWidth && y >= toastY && y < toastY+len(toast)
}
