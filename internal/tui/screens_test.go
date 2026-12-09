package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/theopoc/runny/internal/core"
	"github.com/theopoc/runny/internal/tui/theme"
)

// screenFixtures builds every screen of the TUI in a deterministic state.
func screenFixtures(th *theme.Theme) map[string]func() Model {
	targets := func() []core.Target {
		return []core.Target{
			{ID: "api", RelPath: "api", Selected: true, Children: []string{"api/cmd"}},
			{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Selected: true},
			{ID: "web", RelPath: "web"},
			{ID: "worker", RelPath: "worker", Selected: true},
		}
	}
	base := func() Model {
		model := NewModel(Options{Theme: th, Command: "pnpm test", Targets: targets()})
		model.Status["api"] = core.StatusSucceeded
		model.Status["api/cmd"] = core.StatusFailed
		model.Status["worker"] = core.StatusCancelled
		model.Logs["api"] = "compiling\nerror: build failed\ndone\n"
		return model
	}
	return map[string]func() Model{
		"dashboard": base,
		"output": func() Model {
			model := base()
			model.Focus = FocusLogs
			return model
		},
		"empty": func() Model {
			return NewModel(Options{Theme: th})
		},
		"filter": func() Model {
			model := base()
			model.Focus = FocusFilter
			model.Filter = "api"
			return model
		},
		"filter_error": func() Model {
			model := base()
			model.Focus = FocusFilter
			model.Filter = "re:["
			return model
		},
		"command": func() Model {
			model := base()
			model.openCommandOverlay()
			return model
		},
		"help": func() Model {
			model := base()
			model.ShowHelp = true
			return model
		},
		"palette": func() Model {
			model := base()
			model.ShowPalette = true
			model.Palette = "run"
			return model
		},
		"options": func() Model {
			model := base()
			model.ShowOptions = true
			return model
		},
		"confirm_quit": func() Model {
			model := base()
			model.ConfirmQuit = true
			model.ConfirmQuitYes = true
			return model
		},
		"confirm_cancel": func() Model {
			model := base()
			model.Status["api"] = core.StatusRunning
			model.Status["worker"] = core.StatusQueued
			model.ConfirmCancelAll = true
			return model
		},
		"error": func() Model {
			model := base()
			model.RunError = "command is empty; press : to edit"
			return model
		},
		"notice": func() Model {
			model := base()
			model.Notice = "selected 3 target(s)"
			return model
		},
	}
}

var screenSizes = []struct{ width, height int }{{80, 24}, {120, 40}}

func renderScreen(build func() Model, width, height int) string {
	model, _ := updateWindowSize(build(), width, height)
	return model.View().Content
}

func TestScreenGoldens(t *testing.T) {
	for name, build := range screenFixtures(theme.Default()) {
		for _, size := range screenSizes {
			t.Run(fmt.Sprintf("%s_%dx%d", name, size.width, size.height), func(t *testing.T) {
				view := renderScreen(build, size.width, size.height)
				if got := maxLineWidth(view); got > size.width {
					t.Fatalf("width = %d, want at most %d:\n%s", got, size.width, stripANSI(view))
				}
				if got := strings.Count(view, "\n") + 1; got > size.height {
					t.Fatalf("height = %d, want at most %d:\n%s", got, size.height, stripANSI(view))
				}
				got := stripANSI(view)
				path := filepath.Join("testdata", "screens", fmt.Sprintf("%s_%dx%d.golden", name, size.width, size.height))
				want, err := readGolden(path, got)
				if err != nil {
					t.Fatal(err)
				}
				if got != strings.TrimRight(string(want), "\n") {
					t.Fatalf("golden mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
				}
			})
		}
	}
}

// TestScreensRespectColorProfile renders every screen under each palette and
// color depth and checks that no escape sequence exceeds what the terminal
// announced.
func TestScreensRespectColorProfile(t *testing.T) {
	profiles := map[string]colorprofile.Profile{
		"truecolor": colorprofile.TrueColor,
		"256":       colorprofile.ANSI256,
		"16":        colorprofile.ANSI,
		"mono":      colorprofile.ASCII,
		"plain":     colorprofile.NoTTY,
	}
	for _, mode := range []theme.Mode{theme.Dark, theme.Light} {
		for profileName, profile := range profiles {
			th := theme.New(theme.Options{Mode: mode, Profile: profile})
			for name, build := range screenFixtures(th) {
				t.Run(fmt.Sprintf("%s/%s/%s", mode, profileName, name), func(t *testing.T) {
					view := renderScreen(build, 100, 30)
					trueColor := strings.Contains(view, "38;2;") || strings.Contains(view, "48;2;")
					indexed := strings.Contains(view, "38;5;") || strings.Contains(view, "48;5;")
					switch profile {
					case colorprofile.ANSI256:
						if trueColor {
							t.Fatalf("256-color screen emits truecolor: %q", view)
						}
					case colorprofile.ANSI:
						if trueColor || indexed {
							t.Fatalf("16-color screen emits extended colors: %q", view)
						}
					case colorprofile.ASCII:
						if trueColor || indexed || ansiColorPattern.MatchString(view) {
							t.Fatalf("monochrome screen emits color: %q", view)
						}
					case colorprofile.NoTTY:
						if strings.Contains(view, "\x1b[") {
							t.Fatalf("plain screen emits escape sequences: %q", view)
						}
					}
				})
			}
		}
	}
}

// TestOverlaysPaintNoBackgroundOutsideSelections covers the screens that have
// no row or text selection: nothing on them may set a background.
func TestOverlaysPaintNoBackgroundOutsideSelections(t *testing.T) {
	fixtures := screenFixtures(theme.Default())
	for _, name := range []string{"empty", "help", "confirm_cancel", "error", "notice"} {
		for _, size := range screenSizes {
			model, _ := updateWindowSize(fixtures[name](), size.width, size.height)
			chrome := []string{model.renderRunContext(size.width), model.renderDashboard(size.width), model.renderFooter(size.width)}
			if name == "help" || name == "empty" {
				chrome = append(chrome, model.View().Content)
			}
			for _, rendered := range chrome {
				if containsANSIBackground(rendered) {
					t.Fatalf("%s at %dx%d paints a background: %q", name, size.width, size.height, rendered)
				}
			}
		}
	}
}

// TestFooterKeepsLabelsAtMinimumWidth checks that the narrowest supported
// terminal still shows whole labels for the essential shortcuts.
func TestFooterKeepsLabelsAtMinimumWidth(t *testing.T) {
	for name, build := range screenFixtures(theme.Default()) {
		model, _ := updateWindowSize(build(), theme.MinWidth, theme.MinHeight)
		footer := stripANSI(model.renderFooter(theme.MinWidth))
		if strings.Contains(footer, model.th.Sym.Ellipsis) {
			t.Errorf("%s footer truncates labels at %d columns: %q", name, theme.MinWidth, footer)
		}
	}
}
