package tui

import (
	"os"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/theopoc/runny/internal/tui/theme"
)

// ansiColorPattern matches an SGR sequence that sets a basic foreground or
// background color.
var ansiColorPattern = regexp.MustCompile(`\x1b\[(?:[0-9]+;)*(?:3[0-7]|4[0-7]|9[0-7]|10[0-7])(?:;[0-9]+)*m`)

var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*(\x07|\x1b\\)`)

func stripANSI(value string) string {
	clean := ansiPattern.ReplaceAllString(value, "")
	lines := strings.Split(clean, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

func maxLineWidth(value string) int {
	maxWidth := 0
	for _, line := range strings.Split(stripANSI(value), "\n") {
		if width := lipgloss.Width(line); width > maxWidth {
			maxWidth = width
		}
	}
	return maxWidth
}

// sgrPrefix returns the escape sequence a style opens its text with.
func sgrPrefix(style lipgloss.Style) string {
	return strings.SplitN(style.Render("\x00"), "\x00", 2)[0]
}

// monochromeTheme is the theme of a terminal that asked for no color.
func monochromeTheme() *theme.Theme {
	return theme.New(theme.Options{Mode: theme.Dark, Profile: colorprofile.ASCII})
}

// readGolden returns the golden file at path. With UPDATE_GOLDEN=1 it first
// rewrites the file with got.
func readGolden(path, got string) ([]byte, error) {
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(got+"\n"), 0o644); err != nil {
			return nil, err
		}
	}
	return os.ReadFile(path)
}

// commandMsg runs cmd and returns its message. For a batch it returns the
// first message of type T, without running the commands after it.
func commandMsg[T tea.Msg](cmd tea.Cmd) tea.Msg {
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return msg
	}
	for _, next := range batch {
		if next == nil {
			continue
		}
		if found, ok := next().(T); ok {
			return found
		}
	}
	return nil
}
