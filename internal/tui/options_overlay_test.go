package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/theopoc/runny/internal/core"
	"github.com/theopoc/runny/internal/tui/theme"
)

func TestOptionsScreenOpensNavigatesTogglesAndCloses(t *testing.T) {
	model := NewModel(Options{})
	model, _ = updateKey(model, "O")
	if !model.ShowOptions || model.OptionsPos != 0 {
		t.Fatalf("options state = open %t pos %d", model.ShowOptions, model.OptionsPos)
	}

	model, _ = updateSpecialKey(model, ' ')
	if model.Mode != core.ModeSerial {
		t.Fatalf("mode = %q, want serial", model.Mode)
	}
	model, _ = updateSpecialKey(model, tea.KeyDown)
	model, _ = updateSpecialKey(model, tea.KeyDown)
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if !model.FailFast {
		t.Fatal("enter should toggle fail fast")
	}
	model, _ = updateKey(model, "O")
	if model.ShowOptions {
		t.Fatal("O should close options overlay")
	}
}

func TestOptionsViewNavigationBoundsAndEscape(t *testing.T) {
	model := NewModel(Options{})
	model.ShowOptions = true
	model, _ = updateSpecialKey(model, tea.KeyUp)
	if model.OptionsPos != 0 {
		t.Fatalf("up at first option moved to %d", model.OptionsPos)
	}
	for range len(sessionOptions) + 2 {
		model, _ = updateSpecialKey(model, tea.KeyDown)
	}
	if model.OptionsPos != int(optionMaximize) {
		t.Fatalf("down past last option moved to %d", model.OptionsPos)
	}
	model, _ = updateSpecialKey(model, ' ')
	if !model.Zoom {
		t.Fatal("space on Maximize pane should maximize the focused pane")
	}
	model, _ = updateSpecialKey(model, tea.KeyEsc)
	if model.ShowOptions {
		t.Fatal("escape should close the options view")
	}
}

func TestViewKeysSwitchBetweenRunHistoryAndOptions(t *testing.T) {
	model := NewModel(Options{})
	model, _ = updateKey(model, "3")
	if model.activeView() != viewOptions {
		t.Fatalf("3 should open options, view = %v", model.activeView())
	}
	model, _ = updateKey(model, "2")
	if model.activeView() != viewHistory {
		t.Fatalf("2 should open history from options, view = %v", model.activeView())
	}
	model, _ = updateKey(model, "3")
	if model.activeView() != viewOptions {
		t.Fatalf("3 should open options from history, view = %v", model.activeView())
	}
	model, _ = updateKey(model, "1")
	if model.activeView() != viewRun {
		t.Fatalf("1 should return to run, view = %v", model.activeView())
	}
	model, _ = updateKey(model, "2")
	model, _ = updateKey(model, "1")
	if model.activeView() != viewRun {
		t.Fatalf("1 should return to run from history, view = %v", model.activeView())
	}
}

func TestOptionsOverlayAdjustsWorkersAndReturnsToAuto(t *testing.T) {
	model := NewModel(Options{Mode: core.ModeSerial})
	model.ShowOptions = true
	model.OptionsPos = int(optionWorkers)

	model, _ = updateKey(model, "+")
	if model.Workers != 1 || model.Mode != core.ModeParallel || model.Notice != "workers set to 1" {
		t.Fatalf("workers/mode/notice = %d/%s/%q, want 1/parallel/set notice", model.Workers, model.Mode, model.Notice)
	}
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.Workers != 2 {
		t.Fatalf("enter workers = %d, want 2", model.Workers)
	}
	model, _ = updateKey(model, "-")
	model, _ = updateKey(model, "-")
	if model.Workers != 0 || model.Notice != "workers set to auto" {
		t.Fatalf("decrement workers/notice = %d/%q, want auto", model.Workers, model.Notice)
	}
	model, _ = updateKey(model, "+")
	model, _ = updateKey(model, "a")
	if model.Workers != 0 || model.Mode != core.ModeParallel || model.Notice != "workers set to auto" {
		t.Fatalf("auto workers/mode/notice = %d/%s/%q", model.Workers, model.Mode, model.Notice)
	}
}

func TestOptionsViewVimNavigationMovesSelection(t *testing.T) {
	model := NewModel(Options{})
	model.ShowOptions = true

	model, _ = updateKey(model, "j")
	model, _ = updateKey(model, "j")
	model, _ = updateKey(model, "j")
	if model.OptionsPos != int(optionCaptureOutput) {
		t.Fatalf("j selection = %d, want capture output across the category", model.OptionsPos)
	}
	model, _ = updateKey(model, "k")
	if model.OptionsPos != int(optionFailFast) {
		t.Fatalf("k selection = %d, want stop on first failure", model.OptionsPos)
	}
	model.OptionsPos = int(optionWorkers)
	model, _ = updateKey(model, "l")
	if model.Workers != 1 {
		t.Fatalf("l on workers = %d, want 1", model.Workers)
	}
	model, _ = updateKey(model, "h")
	if model.Workers != 0 {
		t.Fatalf("h on workers = %d, want auto", model.Workers)
	}
}

func TestPaletteCanOpenOptionsOverlay(t *testing.T) {
	model := NewModel(Options{})
	model, _ = runPaletteCommand(model, "options")
	if !model.ShowOptions || model.OptionsPos != 0 {
		t.Fatalf("palette options state = open %t pos %d", model.ShowOptions, model.OptionsPos)
	}
}

func TestOptionsOverlayLoggingInvariants(t *testing.T) {
	model := NewModel(Options{SaveLogs: true})
	model.ShowOptions = true
	model.OptionsPos = int(optionCaptureOutput)
	model, _ = updateSpecialKey(model, ' ')
	if !model.DisableLogging || model.SaveLogs {
		t.Fatalf("capture/save = %t/%t, want disabled/false", !model.DisableLogging, model.SaveLogs)
	}

	model.OptionsPos = int(optionSaveLogs)
	model, _ = updateSpecialKey(model, ' ')
	if model.SaveLogs || model.Notice != "save logs requires capture output" {
		t.Fatalf("save logs state/notice = %t/%q", model.SaveLogs, model.Notice)
	}
}

func TestOptionsOverlayLocksExecutionButKeepsViewMutableDuringRun(t *testing.T) {
	model := NewModel(Options{Workers: 3, Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Status["api"] = core.StatusRunning
	model.ShowOptions = true
	model.OptionsPos = int(optionFailFast)
	model, _ = updateSpecialKey(model, ' ')
	if model.FailFast || !strings.Contains(model.Notice, "locked") {
		t.Fatalf("fail fast/notice = %t/%q", model.FailFast, model.Notice)
	}

	model.OptionsPos = int(optionWorkers)
	model, _ = updateKey(model, "+")
	model, _ = updateKey(model, "a")
	if model.Workers != 3 || !strings.Contains(model.Notice, "locked") {
		t.Fatalf("workers/notice = %d/%q, want locked at 3", model.Workers, model.Notice)
	}

	model.OptionsPos = int(optionFollowOutput)
	model, _ = updateSpecialKey(model, ' ')
	if model.LogFollow {
		t.Fatal("view option should remain mutable during run")
	}
}

func TestOptionsViewRendersEverySettingAtEveryWidth(t *testing.T) {
	for _, th := range []*theme.Theme{theme.Default(), ansi16Theme()} {
		model := NewModel(Options{Theme: th})
		model.ShowOptions = true
		for _, width := range []int{60, 80, 100} {
			rendered := optionsView(model, width, 24)
			plain := stripANSI(rendered)
			for _, want := range []string{
				"Execution", "Logging", "Display", "Serial execution", "Workers", "auto", "Stop on first failure",
				"Capture output", "Save logs", "Follow output", "Maximize pane", "○ off", "● on", "Runs targets one by one",
			} {
				if !strings.Contains(plain, want) {
					t.Fatalf("width %d missing %q:\n%s", width, want, plain)
				}
			}
			for _, line := range strings.Split(rendered, "\n") {
				if got := theme.Width(line); got != width {
					t.Fatalf("width %d line is %d cells wide:\n%s", width, got, plain)
				}
				if !th.Painted() && containsANSIBackground(line) {
					t.Fatalf("options view paints a background without painted surfaces: %q", line)
				}
			}
			if got, want := len(strings.Split(rendered, "\n")), 24-model.bottomRows(24); got != want {
				t.Fatalf("width %d view height = %d, want %d:\n%s", width, got, want, plain)
			}
		}
	}
}

func TestOptionsOverlayRendersConfiguredWorkersAndGuidance(t *testing.T) {
	model := NewModel(Options{Workers: 4})
	model.ShowOptions = true
	model.OptionsPos = int(optionWorkers)
	rendered := stripANSI(optionsView(model, 60, 24))
	for _, want := range []string{"Workers", "4", "Max parallel runs. +/- adjusts; a sets auto."} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("workers option missing %q:\n%s", want, rendered)
		}
	}
}

func TestOptionsViewShowsDetailOfTheCurrentSetting(t *testing.T) {
	model := NewModel(Options{})
	model.ShowOptions = true
	model.OptionsPos = int(optionSaveLogs)
	rendered := stripANSI(optionsView(model, 100, 24))
	for _, want := range []string{"SAVE LOGS", "Persists captured output after each run.", "scope", "this session"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("save logs detail missing %q:\n%s", want, rendered)
		}
	}
	model.OptionsPos = int(optionFollowOutput)
	if rendered := stripANSI(optionsView(model, 60, 24)); !strings.Contains(rendered, "Keeps output pinned to newest line.") {
		t.Fatalf("narrow options view should show the detail under the settings:\n%s", rendered)
	}
}

func TestOptionsViewReplacesTheRunView(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Width = 100
	model.Height = 26
	model.ShowOptions = true
	rendered := stripANSI(model.render())
	for _, want := range []string{"3 Options", "SETTINGS", "session only", "Serial execution"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("options view missing %q:\n%s", want, rendered)
		}
	}
	for _, unwanted := range []string{"TARGETS", "OUTPUT"} {
		if strings.Contains(rendered, unwanted) {
			t.Fatalf("options view should replace the run cards, found %q:\n%s", unwanted, rendered)
		}
	}
	if got := len(strings.Split(rendered, "\n")); got != model.Height {
		t.Fatalf("rendered height = %d, want %d", got, model.Height)
	}
}

func TestOptionsScreenShowsLockedStateWithoutDuplicateToggle(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Status["api"] = core.StatusRunning
	model.ShowOptions = true
	rendered := stripANSI(optionsView(model, 80, 24))
	if !strings.Contains(rendered, "◇ locked") || !strings.Contains(rendered, "Locked until active runs finish") {
		t.Fatalf("locked option state missing:\n%s", rendered)
	}
}

func TestOptionsOverlayFooterFitsNarrowWidth(t *testing.T) {
	model := NewModel(Options{Theme: ansi16Theme()})
	model.ShowOptions = true
	footer := model.renderFooter(60)
	if got := maxLineWidth(footer); got > 60 {
		t.Fatalf("options footer width = %d:\n%s", got, stripANSI(footer))
	}
	for _, want := range []string{"[space] toggle", "[up/down] choose", "[esc] close", "[?] help"} {
		if !strings.Contains(stripANSI(footer), want) {
			t.Fatalf("options footer missing %q:\n%s", want, stripANSI(footer))
		}
	}
}

func TestOptionsOverlayWorkersFooterFitsNarrowWidth(t *testing.T) {
	model := NewModel(Options{Theme: ansi16Theme()})
	model.ShowOptions = true
	model.OptionsPos = int(optionWorkers)
	footer := model.renderFooter(60)
	if got := maxLineWidth(footer); got > 60 {
		t.Fatalf("workers footer width = %d:\n%s", got, stripANSI(footer))
	}
	for _, want := range []string{"[+/-] adjust", "[a] auto", "[up/down] choose", "[esc] close"} {
		if !strings.Contains(stripANSI(footer), want) {
			t.Fatalf("workers footer missing %q:\n%s", want, stripANSI(footer))
		}
	}
}
