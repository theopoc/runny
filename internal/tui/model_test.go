package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"github.com/theopoc/runny/internal/core"
	"github.com/theopoc/runny/internal/history"
	runpkg "github.com/theopoc/runny/internal/run"
	"github.com/theopoc/runny/internal/tui/theme"
)

func TestModelToggleAllWithLowercaseA(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model, _ = updateKey(model, " ")
	if model.Targets[0].Selected {
		t.Fatal("focused target should be deselected")
	}
	model, _ = updateKey(model, "a")
	if !model.Targets[0].Selected || !model.Targets[1].Selected {
		t.Fatal("a should select all targets when one is unselected")
	}
	model, _ = updateKey(model, "a")
	if model.Targets[0].Selected || model.Targets[1].Selected {
		t.Fatal("a should deselect all targets when all are selected")
	}
	model, _ = updateKey(model, "A")
	if model.Targets[0].Selected || model.Targets[1].Selected {
		t.Fatal("uppercase A should not toggle bulk selection")
	}
	if model.Notice != "deselected all 2 target(s)" {
		t.Fatalf("uppercase A should leave notice unchanged, got %q", model.Notice)
	}

	model, _ = updateKey(model, "/")
	model, _ = updateKey(model, "a")
	if model.Filter != "a" {
		t.Fatalf("a should remain text while editing filter, got %q", model.Filter)
	}
}

func TestModelToggleAllIncludesFoldedDescendants(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true, Folded: true, Children: []string{"api/cmd"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Selected: false},
		{ID: "web", RelPath: "web", Selected: true},
	}})

	model, _ = updateKey(model, "a")
	for _, target := range model.Targets {
		if !target.Selected {
			t.Fatalf("a should select folded target %q: %#v", target.ID, model.Targets)
		}
	}
	if model.Notice != "selected all 3 target(s)" {
		t.Fatalf("notice = %q", model.Notice)
	}

	model, _ = updateKey(model, "a")
	for _, target := range model.Targets {
		if target.Selected {
			t.Fatalf("second a should deselect folded target %q: %#v", target.ID, model.Targets)
		}
	}
}

func TestModelToggleSelectsTargetSubtree(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Children: []string{"api/cmd", "api/pkg"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Children: []string{"api/cmd/foo"}, Folded: true},
		{ID: "api/cmd/foo", RelPath: "api/cmd/foo", ParentID: "api/cmd", Depth: 3},
		{ID: "api/pkg", RelPath: "api/pkg", ParentID: "api", Depth: 2},
		{ID: "web", RelPath: "web"},
	}})

	model, _ = updateKey(model, " ")
	for _, target := range model.Targets[:4] {
		if !target.Selected {
			t.Fatalf("%s should be selected with subtree: %#v", target.ID, model.Targets)
		}
	}
	if model.Targets[4].Selected {
		t.Fatalf("sibling target should not be selected: %#v", model.Targets)
	}

	model.Targets[1].Selected = false
	model.Targets[2].Selected = false
	model, _ = updateKey(model, " ")
	for _, target := range model.Targets[:4] {
		if target.Selected {
			t.Fatalf("%s should be deselected with subtree: %#v", target.ID, model.Targets)
		}
	}
}

func TestModelTogglePartiallySelectedFolderSelectsEntireSubtree(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Children: []string{"api/cmd", "api/pkg"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Selected: true},
		{ID: "api/pkg", RelPath: "api/pkg", ParentID: "api", Depth: 2},
	}})

	model, _ = updateKey(model, " ")
	for _, target := range model.Targets {
		if !target.Selected {
			t.Fatalf("%s should be selected from partial subtree: %#v", target.ID, model.Targets)
		}
	}
}

func TestModelToggleAcceptsNamedSpaceKey(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api"}}})

	model, _ = updateNamedKey(model, "space")
	if !model.Targets[0].Selected {
		t.Fatalf("named space key should toggle selection: %#v", model.Targets)
	}
}

func TestModelEscapeClearsFilterActivatedWithEnterAndRestoresTree(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model, _ = updateKey(model, "/")
	model = typeText(model, "api")
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.Filter != "api" || model.Focus != FocusTargets {
		t.Fatalf("enter should activate filter and return to tasks, filter/focus = %q/%v", model.Filter, model.Focus)
	}
	if view := stripANSI(model.View().Content); !strings.Contains(view, "1 of 2 shown") || strings.Contains(view, "web") {
		t.Fatalf("activated filter should show only matching target:\n%s", view)
	}

	model, _ = updateSpecialKey(model, tea.KeyEsc)

	if model.Filter != "" || model.Focus != FocusTargets {
		t.Fatalf("escape should clear activated filter and keep tasks focus, filter/focus = %q/%v", model.Filter, model.Focus)
	}
	if !model.Targets[0].Selected || !model.Targets[1].Selected {
		t.Fatalf("escape should not change selection while clearing filter: %#v", model.Targets)
	}
	if model.Notice != "filter cleared" {
		t.Fatalf("notice = %q, want filter cleared", model.Notice)
	}
	if view := stripANSI(model.View().Content); !strings.Contains(view, "2 of 2") || !strings.Contains(view, "web") {
		t.Fatalf("escape should restore unfiltered directory tree:\n%s", view)
	}
}

func TestModelEscapeClearsFilterWhileEditingAndRestoresTree(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model, _ = updateKey(model, "/")
	model = typeText(model, "api")
	if model.Filter != "api" || model.Focus != FocusFilter {
		t.Fatalf("filter should be applied while editing, filter/focus = %q/%v", model.Filter, model.Focus)
	}

	model, _ = updateSpecialKey(model, tea.KeyEsc)

	if model.Filter != "" || model.Focus != FocusTargets {
		t.Fatalf("escape should clear edited filter and return to tasks, filter/focus = %q/%v", model.Filter, model.Focus)
	}
	if view := stripANSI(model.View().Content); !strings.Contains(view, "2 of 2") || !strings.Contains(view, "web") {
		t.Fatalf("escape should restore unfiltered directory tree:\n%s", view)
	}
}

func TestFilterMatchHighlightFollowsEditFocus(t *testing.T) {
	if os.Getenv("RUNNY_FILTER_COLOR_TEST") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestFilterMatchHighlightFollowsEditFocus$")
		for _, entry := range os.Environ() {
			if !strings.HasPrefix(entry, "NO_COLOR=") {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		cmd.Env = append(cmd.Env, "RUNNY_FILTER_COLOR_TEST=1")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("color subprocess: %v\n%s", err, output)
		}
		return
	}
	profile := lipgloss.Writer.Profile
	lipgloss.Writer.Profile = colorprofile.TrueColor
	t.Cleanup(func() { lipgloss.Writer.Profile = profile })
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "runny", RelPath: "runny"}}})
	model.Focus = FocusFilter
	model.Filter = "runny"

	yellowBackground := sgrPrefix(model.th.Text.Match)
	if name := model.renderTargetDisplayName("runny"); !strings.Contains(name, yellowBackground) {
		t.Fatalf("filter edit should highlight matching characters: %q", name)
	}
	editingRow := model.renderTargetRow(0, model.Targets[0], 60)
	if !strings.Contains(editingRow, yellowBackground) {
		t.Fatalf("focused matching target should retain match highlight: %q", editingRow)
	}

	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.Filter != "runny" || model.Focus != FocusTargets {
		t.Fatalf("enter should retain filter and return to tasks, filter/focus = %q/%v", model.Filter, model.Focus)
	}
	if name := model.renderTargetDisplayName("runny"); containsANSIBackground(name) {
		t.Fatalf("validated filter should remove match background: %q", name)
	}
	validatedRow := model.renderTargetRow(0, model.Targets[0], 60)

	model, _ = updateKey(model, "/")
	if name := model.renderTargetDisplayName("runny"); !strings.Contains(name, yellowBackground) {
		t.Fatalf("reopened filter should restore match highlight: %q", name)
	}

	model.Filter = "'runny"
	if name := model.renderTargetDisplayName("runny"); !strings.Contains(name, yellowBackground) {
		t.Fatalf("exact filter edit should highlight matching characters: %q", name)
	}

	regexModel := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "runny-runny", RelPath: "runny-runny"}}})
	regexModel.Focus = FocusFilter
	regexModel.Filter = `re:runny`
	regexEditingRow := regexModel.renderTargetRow(0, regexModel.Targets[0], 60)
	if count := strings.Count(regexEditingRow, yellowBackground); count != 2 {
		t.Fatalf("regex edit should highlight every match, got %d highlights: %q", count, regexEditingRow)
	}
	regexModel, _ = updateSpecialKey(regexModel, tea.KeyEnter)
	regexValidatedRow := regexModel.renderTargetRow(0, regexModel.Targets[0], 60)
	if containsANSIBackground(regexModel.renderTargetDisplayName("runny-runny")) {
		t.Fatalf("validated regex filter should remove match backgrounds: %q", regexValidatedRow)
	}

	nestedModel := NewModel(Options{Targets: []core.Target{
		{ID: "api", Name: "api", RelPath: "api", Children: []string{"api/cmd"}},
		{ID: "api/cmd", Name: "cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2},
	}})
	nestedModel.Focus = FocusFilter
	nestedModel.Filter = `re:^api/(cmd|pkg)$`
	if name := nestedModel.renderTargetName(nestedModel.Targets[1]); !strings.Contains(name, yellowBackground) {
		t.Fatalf("nested target should highlight visible basename portion of path match: %q", name)
	}

	got := fmt.Sprintf(
		"editing:\n%q\n\nvalidated:\n%q\n\nregex editing:\n%q\n\nregex validated:\n%q",
		editingRow,
		validatedRow,
		regexEditingRow,
		regexValidatedRow,
	)
	want, err := readGolden("testdata/TestFilterMatchHighlightFollowsEditFocus.golden", got)
	if err != nil {
		t.Fatalf("read golden: %v\n--- got ---\n%s", err, got)
	}
	if got != strings.TrimRight(string(want), "\n") {
		t.Fatalf("golden mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestModelSpaceKeepsSelectionBehaviorWithActivatedFilter(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model.Filter = "api"

	model, _ = updateKey(model, " ")

	if model.Filter != "api" {
		t.Fatalf("space should not clear activated filter, filter = %q", model.Filter)
	}
	if model.Targets[0].Selected || !model.Targets[1].Selected {
		t.Fatalf("space should toggle only focused filtered target: %#v", model.Targets)
	}
}

func TestFilterFocusSpaceRemainsPartOfQuery(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model.Focus = FocusFilter
	model.Filter = "api"

	model, _ = updateKey(model, " ")

	if model.Filter != "api " || model.Focus != FocusFilter {
		t.Fatalf("space should remain editable before filter activation, filter/focus = %q/%v", model.Filter, model.Focus)
	}
}

func TestModelStartsWithTasksFocusWhenCommandIsEmpty(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})

	if model.Focus != FocusTargets {
		t.Fatalf("focus = %v, want tasks", model.Focus)
	}
}

func TestModelMovesCursorWithArrowKeys(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model, _ = updateSpecialKey(model, tea.KeyDown)
	if model.Cursor != 1 {
		t.Fatalf("cursor = %d, want 1", model.Cursor)
	}
	model, _ = updateSpecialKey(model, tea.KeyUp)
	if model.Cursor != 0 {
		t.Fatalf("cursor = %d, want 0", model.Cursor)
	}
	model, _ = updateSpecialKey(model, tea.KeyDown)
	model, _ = updateKey(model, " ")
	if model.Targets[1].Selected {
		t.Fatal("second target should be deselected after moving cursor")
	}
}

func TestTargetNavigationStopsAtVisibleListEdges(t *testing.T) {
	targets := []core.Target{
		{ID: "apps", RelPath: "apps", Children: []string{"api"}, Folded: true},
		{ID: "api", RelPath: "apps/api", ParentID: "apps"},
		{ID: "web", RelPath: "web"},
	}

	tests := []struct {
		name       string
		cursor     int
		update     func(Model) Model
		wantCursor int
	}{
		{
			name:   "arrow up at first",
			cursor: 0,
			update: func(model Model) Model {
				model, _ = updateSpecialKey(model, tea.KeyUp)
				return model
			},
			wantCursor: 0,
		},
		{
			name:   "vim up at first",
			cursor: 0,
			update: func(model Model) Model {
				model, _ = updateKey(model, "k")
				return model
			},
			wantCursor: 0,
		},
		{
			name:   "wheel up at first",
			cursor: 0,
			update: func(model Model) Model {
				updated, _ := model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
				return updated.(Model)
			},
			wantCursor: 0,
		},
		{
			name:   "arrow down at last",
			cursor: 2,
			update: func(model Model) Model {
				model, _ = updateSpecialKey(model, tea.KeyDown)
				return model
			},
			wantCursor: 2,
		},
		{
			name:   "vim down at last",
			cursor: 2,
			update: func(model Model) Model {
				model, _ = updateKey(model, "j")
				return model
			},
			wantCursor: 2,
		},
		{
			name:   "wheel down at last",
			cursor: 2,
			update: func(model Model) Model {
				updated, _ := model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
				return updated.(Model)
			},
			wantCursor: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := NewModel(Options{Targets: targets})
			model.Height = 20
			model.Cursor = tt.cursor
			model.ensureDirectoryOffset()
			wantOffset := model.DirectoryOffset

			model = tt.update(model)

			if model.Cursor != tt.wantCursor || model.DirectoryOffset != wantOffset {
				t.Fatalf("edge navigation = cursor %d, offset %d; want cursor %d, offset %d", model.Cursor, model.DirectoryOffset, tt.wantCursor, wantOffset)
			}
		})
	}
}

func TestFilteredMatchNavigationStopsAtFirstAndLastMatch(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{
		{ID: "api", RelPath: "api"},
		{ID: "web", RelPath: "web"},
		{ID: "worker", RelPath: "worker"},
	}})
	model.Filter = "w"
	model.ensureCursorVisible()

	model, _ = updateKey(model, "N")
	if model.Cursor != 1 {
		t.Fatalf("previous match at first = cursor %d, want 1", model.Cursor)
	}

	model, _ = updateKey(model, "n")
	model, _ = updateKey(model, "n")
	if model.Cursor != 2 {
		t.Fatalf("next match past last = cursor %d, want 2", model.Cursor)
	}
}

func TestTargetNavigationKeepsViewportAtListEdges(t *testing.T) {
	targets := make([]core.Target, 20)
	for i := range targets {
		targets[i] = core.Target{ID: fmt.Sprintf("target-%d", i), RelPath: fmt.Sprintf("target-%d", i)}
	}

	for _, tt := range []struct {
		name   string
		update func(Model) Model
	}{
		{
			name: "keyboard",
			update: func(model Model) Model {
				model, _ = updateSpecialKey(model, tea.KeyDown)
				return model
			},
		},
		{
			name: "mouse wheel",
			update: func(model Model) Model {
				updated, _ := model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
				return updated.(Model)
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			model := NewModel(Options{Targets: targets})
			model.Height = 20
			model.Cursor = len(targets) - 1
			model.ensureDirectoryOffset()
			wantOffset := model.DirectoryOffset
			if wantOffset == 0 {
				t.Fatal("test setup should place the viewport below its initial offset")
			}

			model = tt.update(model)

			if model.Cursor != len(targets)-1 || model.DirectoryOffset != wantOffset {
				t.Fatalf("navigation past last = cursor %d, offset %d; want cursor %d, offset %d", model.Cursor, model.DirectoryOffset, len(targets)-1, wantOffset)
			}
		})
	}
}

func TestOutputFocusIgnoresTaskArrowNavigation(t *testing.T) {
	for _, key := range []rune{tea.KeyUp, tea.KeyDown} {
		t.Run(tea.KeyPressMsg(tea.Key{Code: key}).String(), func(t *testing.T) {
			model := NewModel(Options{Command: "test", Targets: []core.Target{
				{ID: "api", RelPath: "api", Selected: true},
				{ID: "web", RelPath: "web", Selected: true},
			}})
			model.Focus = FocusLogs

			model, _ = updateSpecialKey(model, key)

			if model.Cursor != 0 {
				t.Fatalf("cursor = %d, want unchanged 0 while output is focused", model.Cursor)
			}
		})
	}
}

func TestOutputFocusIgnoresTaskRunShortcuts(t *testing.T) {
	t.Run("run", func(t *testing.T) {
		var spec runpkg.Spec
		model := NewModel(Options{
			Command:  "test",
			Targets:  []core.Target{{ID: "api", RelPath: "api", Selected: true}},
			startRun: fakeStart(&fakeActiveRun{}, &spec),
		})
		model.Focus = FocusLogs

		model, cmd := updateSpecialKey(model, tea.KeyEnter)

		if cmd != nil || model.Running || spec.Command != "" {
			t.Fatalf("output-focused run changed state: cmd=%v running=%t spec=%#v", cmd != nil, model.Running, spec)
		}
	})

	t.Run("rerun failed", func(t *testing.T) {
		model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
		model.Focus = FocusLogs
		model.Status["api"] = core.StatusFailed

		model, _ = updateKey(model, "R")

		if model.ConfirmRun {
			t.Fatal("output-focused rerun should not open task run confirmation")
		}
	})
}

func TestModelFocusAndFilteredMatchNavigation(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
		{ID: "worker", RelPath: "worker", Selected: true},
	}})
	model, _ = updateKey(model, "tab")
	if model.Focus != FocusLogs {
		t.Fatalf("focus = %v, want preview", model.Focus)
	}
	model, _ = updateKey(model, "shift+tab")
	if model.Focus != FocusTargets {
		t.Fatalf("focus = %v, want targets", model.Focus)
	}

	model, _ = updateKey(model, "/")
	model, _ = updateKey(model, "W")
	if model.Cursor != 1 {
		t.Fatalf("cursor = %d, want first filtered match", model.Cursor)
	}
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	model, _ = updateKey(model, "n")
	if model.Cursor != 2 {
		t.Fatalf("cursor = %d, want next filtered match", model.Cursor)
	}
	model, _ = updateKey(model, "N")
	if model.Cursor != 1 {
		t.Fatalf("cursor = %d, want previous filtered match", model.Cursor)
	}
	model, _ = updateKey(model, "c")
	if model.Focus != FocusTargets || model.ShowCommand {
		t.Fatalf("c should have no action, focus/overlay = %v/%t", model.Focus, model.ShowCommand)
	}
	model, _ = updateKey(model, ":")
	if model.Focus != FocusCommand || !model.ShowCommand {
		t.Fatalf(": should open command overlay, focus/overlay = %v/%t", model.Focus, model.ShowCommand)
	}
}

func TestCommandOverlayCancelsDraftAndRestoresFocus(t *testing.T) {
	model := NewModel(Options{Command: "go test ./...", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Focus = FocusLogs
	model, _ = updateKey(model, ":")
	model = typeText(model, " -race")
	if model.Command != "go test ./... -race" {
		t.Fatalf("edited command = %q", model.Command)
	}

	model, _ = updateSpecialKey(model, tea.KeyEsc)
	if model.ShowCommand || model.Focus != FocusLogs || model.Command != "go test ./..." {
		t.Fatalf("cancel state = overlay %t, focus %v, command %q", model.ShowCommand, model.Focus, model.Command)
	}
}

func TestCommandOverlayEnterRunsAndCloses(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model, _ = updateKey(model, ":")
	model = typeText(model, "echo ok")
	model, cmd := updateSpecialKey(model, tea.KeyEnter)
	if cmd == nil || model.ShowCommand || model.Focus != FocusTargets {
		t.Fatalf("submit state = cmd %v, overlay %t, focus %v", cmd, model.ShowCommand, model.Focus)
	}
}

func TestCommandOverlayRejectsEmptyCommandWithoutClosing(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model, _ = updateKey(model, ":")
	model, cmd := updateSpecialKey(model, tea.KeyEnter)
	if cmd != nil || !model.ShowCommand || model.RunError != "command is empty" {
		t.Fatalf("empty submit = cmd %v, overlay %t, error %q", cmd, model.ShowCommand, model.RunError)
	}
}

func TestModifiedKeyTextPreservesCommandOverlayBindings(t *testing.T) {
	model := NewModel(Options{Command: "echo original", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	updated, _ := model.Update(tea.KeyPressMsg(tea.Key{Code: 'P', Text: "P", Mod: tea.ModCtrl}))
	model = updated.(Model)
	if !model.ShowPalette {
		t.Fatal("ctrl+p with text payload should open command palette")
	}

	model.ShowPalette = false
	model.openCommandOverlay()
	updated, _ = model.Update(tea.KeyPressMsg(tea.Key{Code: 'U', Text: "U", Mod: tea.ModCtrl}))
	model = updated.(Model)
	if model.Command != "" {
		t.Fatalf("ctrl+u with text payload should clear command, got %q", model.Command)
	}
}

func TestMouseWheelMovesFocusedTaskSelectionOneVisibleTarget(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "hidden", RelPath: "hidden", ParentID: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model.Targets[0].Children = []string{"hidden"}
	model.Targets[0].Folded = true

	updated, _ := model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	model = updated.(Model)
	if model.Cursor != 2 {
		t.Fatalf("cursor after wheel down = %d, want next visible target 2", model.Cursor)
	}

	updated, _ = model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	model = updated.(Model)
	if model.Cursor != 0 {
		t.Fatalf("cursor after wheel up = %d, want previous visible target 0", model.Cursor)
	}

	targets := make([]core.Target, 20)
	for i := range targets {
		targets[i] = core.Target{ID: fmt.Sprintf("target-%d", i), RelPath: fmt.Sprintf("target-%d", i)}
	}
	model = NewModel(Options{Targets: targets})
	model.Height = 20
	model.Cursor = 10
	model.ensureDirectoryOffset()
	initialOffset := model.DirectoryOffset
	updated, _ = model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	model = updated.(Model)
	if model.Cursor != 11 || model.DirectoryOffset < initialOffset {
		t.Fatalf("wheel beyond viewport = cursor %d, offset %d; want cursor 11 and offset >= %d", model.Cursor, model.DirectoryOffset, initialOffset)
	}
}

func TestMouseWheelScrollsFocusedOutputThreeLines(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Focus = FocusLogs
	model.Height = 32
	model.LogFollow = true
	lines := make([]string, 80)
	for i := range lines {
		lines[i] = fmt.Sprintf("line-%02d", i+1)
	}
	model.Logs["api"] = strings.Join(lines, "\n")

	updated, _ := model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	model = updated.(Model)
	_, visible := model.outputViewportDimensions()
	bottom := len(lines) - visible
	if model.outputViewport.YOffset() != bottom-3 || model.LogFollow {
		t.Fatalf("wheel up output state = offset %d, follow %t; want %d, false", model.outputViewport.YOffset(), model.LogFollow, bottom-3)
	}

	updated, _ = model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	model = updated.(Model)
	if model.outputViewport.YOffset() != bottom {
		t.Fatalf("wheel down output offset = %d, want %d", model.outputViewport.YOffset(), bottom)
	}

	updated, _ = model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	model = updated.(Model)
	updated, _ = model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	model = updated.(Model)
	if model.outputViewport.YOffset() != bottom-3 {
		t.Fatalf("wheel up after overscroll offset = %d, want %d", model.outputViewport.YOffset(), bottom-3)
	}
}

func TestMouseWheelIsIgnoredOutsidePaneInteraction(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*Model)
	}{
		{name: "command input", setup: func(m *Model) { m.Focus = FocusCommand }},
		{name: "filter input", setup: func(m *Model) { m.Focus = FocusFilter }},
		{name: "help overlay", setup: func(m *Model) { m.ShowHelp = true }},
		{name: "history overlay", setup: func(m *Model) { m.ShowHistory = true }},
		{name: "palette", setup: func(m *Model) { m.ShowPalette = true }},
		{name: "options", setup: func(m *Model) { m.ShowOptions = true }},
		{name: "run confirmation", setup: func(m *Model) { m.ConfirmRun = true }},
		{name: "cancel confirmation", setup: func(m *Model) { m.ConfirmCancelAll = true }},
		{name: "quit confirmation", setup: func(m *Model) { m.ConfirmQuit = true }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := NewModel(Options{Targets: []core.Target{
				{ID: "api", RelPath: "api", Selected: true},
				{ID: "web", RelPath: "web", Selected: true},
			}})
			model.outputViewport.SetWidth(80)
			model.outputViewport.SetContentLines(strings.Split(strings.Repeat("line\n", 20), "\n"))
			model.outputViewport.SetHeight(5)
			model.outputViewport.SetYOffset(6)
			tt.setup(&model)

			updated, _ := model.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
			model = updated.(Model)
			if model.Cursor != 0 || model.outputViewport.YOffset() != 6 {
				t.Fatalf("wheel changed state: cursor %d, offset %d", model.Cursor, model.outputViewport.YOffset())
			}
		})
	}
}

func TestKeyboardOutputScrollKeepsExistingTailBehavior(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Focus = FocusLogs
	model.LogFollow = true
	model.Logs["api"] = strings.Repeat("line\n", 80)

	model, _ = updateKey(model, "pagedown")
	if model.outputViewport.YOffset() != 5 || model.LogFollow {
		t.Fatalf("keyboard scroll state = offset %d, follow %t; want 5, false", model.outputViewport.YOffset(), model.LogFollow)
	}
}

func TestPhysicalPageKeysPauseOutputFollow(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{
		{Code: tea.KeyPgUp},
		{Code: tea.KeyPgDown},
	} {
		model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
		model.Focus = FocusLogs
		model.LogFollow = true
		model.Logs["api"] = strings.Repeat("line\n", 80)

		updated, _ := model.Update(key)
		model = updated.(Model)
		if model.LogFollow {
			t.Fatalf("physical %q should pause output follow", key.String())
		}
	}
}

func TestTabFocusTogglesVisiblePanels(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})

	model.Focus = FocusCommand
	model, _ = updateKey(model, "tab")
	if model.Focus != FocusTargets {
		t.Fatalf("tab from command focus = %v, want tasks", model.Focus)
	}

	model.Focus = FocusFilter
	model, _ = updateKey(model, "tab")
	if model.Focus != FocusTargets {
		t.Fatalf("tab from filter focus = %v, want tasks", model.Focus)
	}

	model.Focus = FocusTargets
	model, _ = updateKey(model, "tab")
	if model.Focus != FocusLogs {
		t.Fatalf("tab from tasks focus = %v, want preview", model.Focus)
	}

	model, _ = updateKey(model, "tab")
	if model.Focus != FocusTargets {
		t.Fatalf("tab from preview focus = %v, want tasks", model.Focus)
	}
}

func TestMouseClickFocusesSplitPaneWithoutChangingTaskState(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web"},
	}})
	model.Width = 120
	model.Height = 26
	model.Cursor = 1
	model.Notice = "keep me"

	panelTop := model.panelTop()
	updated, _ := model.Update(tea.MouseClickMsg{X: 71, Y: panelTop, Button: tea.MouseLeft})
	model = updated.(Model)
	if model.Focus != FocusLogs {
		t.Fatalf("output border click focus = %v, want output", model.Focus)
	}
	if model.Cursor != 1 || !model.Targets[0].Selected || model.Targets[1].Selected {
		t.Fatalf("output click changed task state: cursor=%d targets=%#v", model.Cursor, model.Targets)
	}
	if model.Notice != "keep me" {
		t.Fatalf("output click notice = %q, want unchanged", model.Notice)
	}

	updated, _ = model.Update(tea.MouseClickMsg{X: 0, Y: 23, Button: tea.MouseLeft})
	model = updated.(Model)
	if model.Focus != FocusTargets {
		t.Fatalf("tasks border click focus = %v, want tasks", model.Focus)
	}
}

func TestMouseClickMovesCursorToVisibleDirectoryRow(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "apps", RelPath: "apps", Children: []string{"api"}, Folded: true, Selected: true},
		{ID: "api", RelPath: "apps/api", ParentID: "apps", Selected: true},
		{ID: "web", RelPath: "web"},
	}})
	model.Width = 120
	model.Height = 26
	model.Focus = FocusLogs
	model.Notice = "keep me"
	model.LogFollow = false
	model.Logs["apps"] = strings.Repeat("apps output\n", 40)
	model.Logs["web"] = strings.Repeat("web output\n", 40)
	model.syncOutputViewport()
	model.outputViewport.SetYOffset(4)
	if got := model.outputViewport.YOffset(); got != 4 {
		t.Fatalf("test setup output offset = %d, want 4", got)
	}

	_, leftWidth, _ := model.panelDimensions(model.Width, model.Height)
	updated, _ := model.Update(tea.MouseClickMsg{X: leftWidth - 2, Y: firstTargetY(model) + 1, Button: tea.MouseLeft})
	model = updated.(Model)

	if model.Focus != FocusTargets || model.Cursor != 2 {
		t.Fatalf("directory click state = focus %v, cursor %d; want tasks, 2", model.Focus, model.Cursor)
	}
	if !model.Targets[0].Selected || !model.Targets[1].Selected || model.Targets[2].Selected || !model.Targets[0].Folded {
		t.Fatalf("directory click changed selection or fold state: %#v", model.Targets)
	}
	if model.Notice != "keep me" || model.LogFollow || model.outputViewport.YOffset() != 4 {
		t.Fatalf("directory click changed unrelated state: notice %q, follow %t, output offset %d", model.Notice, model.LogFollow, model.outputViewport.YOffset())
	}
	if output := strings.Join(model.renderLogPanel(60, 10), "\n"); !strings.Contains(output, "web output") {
		t.Fatalf("directory click did not switch output target:\n%s", output)
	}

	updated, _ = model.Update(tea.MouseClickMsg{X: 2, Y: firstTargetY(model) + 1, Button: tea.MouseLeft})
	model = updated.(Model)
	if model.Cursor != 2 {
		t.Fatalf("repeated directory click cursor = %d, want 2", model.Cursor)
	}
}

func TestMouseClickDirectoryRowAccountsForViewportOffset(t *testing.T) {
	targets := make([]core.Target, 20)
	for i := range targets {
		targets[i] = core.Target{ID: fmt.Sprintf("target-%d", i), RelPath: fmt.Sprintf("target-%d", i)}
	}
	model := NewModel(Options{Targets: targets})
	model.Width = 120
	model.Height = 20
	model.DirectoryOffset = 5

	panelHeight, _, _ := model.panelDimensions(model.Width, model.Height)
	lastVisibleRow := panelHeight - theme.PanelChromeHeight - model.directoryHeadRows() - 1
	for _, tt := range []struct {
		name       string
		row        int
		wantCursor int
	}{
		{name: "first visible", row: 0, wantCursor: 5},
		{name: "last visible", row: lastVisibleRow, wantCursor: 5 + lastVisibleRow},
	} {
		t.Run(tt.name, func(t *testing.T) {
			current := model
			updated, _ := current.Update(tea.MouseClickMsg{X: 2, Y: firstTargetY(model) + tt.row, Button: tea.MouseLeft})
			current = updated.(Model)
			if current.Cursor != tt.wantCursor || current.DirectoryOffset != 5 {
				t.Fatalf("click row %d = cursor %d, offset %d; want cursor %d, offset 5", tt.row, current.Cursor, current.DirectoryOffset, tt.wantCursor)
			}
		})
	}
}

func TestMouseClickDirectoryRowKeepsActiveFilter(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{
		{ID: "apps", RelPath: "apps", Children: []string{"api"}},
		{ID: "api", RelPath: "apps/api", ParentID: "apps"},
		{ID: "web", RelPath: "web"},
	}})
	model.Width = 120
	model.Height = 26
	model.Focus = FocusFilter
	model.Filter = "api"
	model.Cursor = 1

	panelTop := model.panelTop()
	updated, _ := model.Update(tea.MouseClickMsg{X: 2, Y: panelTop + 3, Button: tea.MouseLeft})
	model = updated.(Model)

	if model.Focus != FocusTargets || model.Cursor != 0 {
		t.Fatalf("filtered context click = focus %v, cursor %d; want tasks, 0", model.Focus, model.Cursor)
	}
	if model.Filter != "api" {
		t.Fatalf("filtered context click changed query to %q", model.Filter)
	}
}

func TestMouseClickDirectoryRowInSinglePaneLayouts(t *testing.T) {
	for _, tt := range []struct {
		name  string
		width int
		zoom  bool
	}{
		{name: "sixty column compact", width: 60},
		{name: "zoomed tasks", width: 120, zoom: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			model := NewModel(Options{Targets: []core.Target{
				{ID: "api", RelPath: "api"},
				{ID: "web", RelPath: "web"},
			}})
			model.Width = tt.width
			model.Height = 20
			model.Zoom = tt.zoom
			model.Focus = FocusCommand

			updated, _ := model.Update(tea.MouseClickMsg{X: model.Width - 2, Y: firstTargetY(model) + 1, Button: tea.MouseLeft})
			model = updated.(Model)
			if model.Focus != FocusTargets || model.Cursor != 1 {
				t.Fatalf("single-pane directory click = focus %v, cursor %d; want tasks, 1", model.Focus, model.Cursor)
			}
		})
	}
}

func TestMouseClickNonDirectoryAreaOnlyFocusesTasks(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{
		{ID: "api", RelPath: "api"},
		{ID: "web", RelPath: "web"},
	}})
	model.Width = 120
	model.Height = 26
	model.Focus = FocusLogs
	model.Cursor = 1

	panelTop := model.panelTop()
	panelHeight, _, _ := model.panelDimensions(model.Width, model.Height)
	for _, tt := range []struct {
		name string
		x    int
		y    int
	}{
		{name: "title", x: 2, y: panelTop},
		{name: "head row", x: 2, y: panelTop + 1},
		{name: "target row margin", x: 0, y: firstTargetY(model)},
		{name: "empty area", x: 2, y: panelTop + panelHeight - 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			current := model
			updated, _ := current.Update(tea.MouseClickMsg{X: tt.x, Y: tt.y, Button: tea.MouseLeft})
			current = updated.(Model)
			if current.Focus != FocusTargets || current.Cursor != 1 {
				t.Fatalf("non-directory click = focus %v, cursor %d; want tasks, 1", current.Focus, current.Cursor)
			}
		})
	}
}

func TestMouseClickDirectoryRowIgnoresOtherButtonsAndModifiers(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{
		{ID: "api", RelPath: "api"},
		{ID: "web", RelPath: "web"},
	}})
	model.Width = 120
	model.Height = 26
	model.Focus = FocusLogs

	y := firstTargetY(model) + 1
	for _, tt := range []struct {
		name  string
		click tea.MouseClickMsg
	}{
		{name: "middle button", click: tea.MouseClickMsg{X: 2, Y: y, Button: tea.MouseMiddle}},
		{name: "shift left click", click: tea.MouseClickMsg{X: 2, Y: y, Button: tea.MouseLeft, Mod: tea.ModShift}},
		{name: "alt left click", click: tea.MouseClickMsg{X: 2, Y: y, Button: tea.MouseLeft, Mod: tea.ModAlt}},
		{name: "ctrl left click", click: tea.MouseClickMsg{X: 2, Y: y, Button: tea.MouseLeft, Mod: tea.ModCtrl}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			updated, _ := model.Update(tt.click)
			current := updated.(Model)
			if current.Focus != FocusLogs || current.Cursor != 0 {
				t.Fatalf("ignored click = focus %v, cursor %d; want output, 0", current.Focus, current.Cursor)
			}
		})
	}
}

func TestPaneFocusStartsBelowTheRunHeaderAndIgnoresTheFilterRow(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api"}}})
	model.Width = 120
	model.Height = 26

	top := model.panelTop()
	for y := range top {
		if _, hit := model.paneFocusAt(1, y); hit {
			t.Fatalf("row %d above the cards should not hit a pane", y)
		}
	}
	if focus, hit := model.paneFocusAt(1, top); !hit || focus != FocusTargets {
		t.Fatalf("first card row = (%v, %t), want tasks hit", focus, hit)
	}

	// The filter is edited inside the targets card: the cards do not move.
	model.Focus = FocusFilter
	if model.panelTop() != top {
		t.Fatalf("filter moved the cards from row %d to %d", top, model.panelTop())
	}
	if focus, hit := model.paneFocusAt(1, top); !hit || focus != FocusTargets {
		t.Fatalf("first card row while filtering = (%v, %t), want tasks hit", focus, hit)
	}
}

func TestMouseClickIgnoresUnavailablePanes(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*Model)
		click tea.MouseClickMsg
		want  Focus
	}{
		{
			name:  "right button",
			click: tea.MouseClickMsg{X: 80, Y: 10, Button: tea.MouseRight},
			want:  FocusTargets,
		},
		{
			name:  "panel gap",
			click: tea.MouseClickMsg{X: 51, Y: 10, Button: tea.MouseLeft},
			want:  FocusTargets,
		},
		{
			name: "overlay",
			setup: func(m *Model) {
				m.ShowHelp = true
			},
			click: tea.MouseClickMsg{X: 80, Y: 10, Button: tea.MouseLeft},
			want:  FocusTargets,
		},
		{
			name: "compact output remains visible",
			setup: func(m *Model) {
				m.Width = 95
				m.Focus = FocusLogs
			},
			click: tea.MouseClickMsg{X: 0, Y: 5, Button: tea.MouseLeft},
			want:  FocusLogs,
		},
		{
			name: "compact tasks receives focus from command",
			setup: func(m *Model) {
				m.Width = 95
				m.Focus = FocusCommand
			},
			click: tea.MouseClickMsg{X: 50, Y: 10, Button: tea.MouseLeft},
			want:  FocusTargets,
		},
		{
			name: "zoomed output remains visible",
			setup: func(m *Model) {
				m.Zoom = true
				m.Focus = FocusLogs
			},
			click: tea.MouseClickMsg{X: 0, Y: 5, Button: tea.MouseLeft},
			want:  FocusLogs,
		},
		{
			name: "zoomed tasks receives focus from filter",
			setup: func(m *Model) {
				m.Zoom = true
				m.Focus = FocusFilter
			},
			click: tea.MouseClickMsg{X: 50, Y: 10, Button: tea.MouseLeft},
			want:  FocusTargets,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api"}}})
			model.Width = 120
			model.Height = 26
			if tt.setup != nil {
				tt.setup(&model)
			}

			updated, _ := model.Update(tt.click)
			if got := updated.(Model).Focus; got != tt.want {
				t.Fatalf("focus = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestViewEnablesMouseCellMotion(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api"}}})
	view := model.View()
	if view.MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("mouse mode = %v, want cell motion", view.MouseMode)
	}
}

func TestFooterIsContextual(t *testing.T) {
	model := NewModel(Options{Theme: ansi16Theme(), Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	tasksFooter := stripANSI(model.renderFooter(120))
	if got := len(strings.Split(tasksFooter, "\n")); got != 1 {
		t.Fatalf("tasks footer lines = %d, want 1:\n%s", got, tasksFooter)
	}
	wantTasksFooter := "[enter] run  [space] select  [/] filter  [:] command  [f/r/o] status  [x] cancel  [tab] output  [?] help  [q] quit"
	if got := strings.TrimSpace(tasksFooter); got != wantTasksFooter {
		t.Fatalf("tasks footer = %q, want %q", got, wantTasksFooter)
	}
	normalizedTasksFooter := strings.Join(strings.Fields(tasksFooter), " ")
	for _, want := range []string{"[enter] run", "[:] command", "[space] select", "[/] filter", "[f/r/o] status", "[x] cancel", "[tab] output", "[?] help", "[q] quit"} {
		if !strings.Contains(normalizedTasksFooter, want) {
			t.Fatalf("tasks footer should contain %q:\n%s", want, tasksFooter)
		}
	}
	for _, hidden := range []string{"tab focus", "c Command", "a Toggle", "h/l Fold", "a Select All", "←/→ Fold"} {
		if strings.Contains(tasksFooter, hidden) {
			t.Fatalf("tasks footer should not use stale label %q:\n%s", hidden, tasksFooter)
		}
	}
	compactTasksFooter := stripANSI(model.renderFooter(80))
	if got := len(strings.Split(compactTasksFooter, "\n")); got != 1 {
		t.Fatalf("compact tasks footer lines = %d, want 1:\n%s", got, compactTasksFooter)
	}
	wantCompactTasksFooter := "[enter] run  [space] sel  [/] filter  [:] cmd  [tab] out  [?] help  [q] quit"
	if got := strings.TrimSpace(compactTasksFooter); got != wantCompactTasksFooter {
		t.Fatalf("80-column tasks footer = %q, want %q", got, wantCompactTasksFooter)
	}
	if got := maxLineWidth(compactTasksFooter); got > 80 {
		t.Fatalf("compact tasks footer width = %d:\n%s", got, compactTasksFooter)
	}
	narrowTasksFooter := stripANSI(model.renderFooter(60))
	normalizedNarrowFooter := strings.Join(strings.Fields(narrowTasksFooter), " ")
	wantNarrowFooter := "[enter] run  [space] sel  [tab] out  [?] help  [q] quit"
	if got := strings.TrimSpace(narrowTasksFooter); got != wantNarrowFooter {
		t.Fatalf("60-column tasks footer = %q, want %q", got, wantNarrowFooter)
	}
	for _, want := range []string{"[enter] run", "[space] sel", "[tab] out", "[?] help", "[q] quit"} {
		if !strings.Contains(normalizedNarrowFooter, want) {
			t.Fatalf("narrow tasks footer should contain %q:\n%s", want, narrowTasksFooter)
		}
	}
	if strings.Contains(narrowTasksFooter, "~") {
		t.Fatalf("narrow tasks footer should not expose clipped labels:\n%s", narrowTasksFooter)
	}
	if got := maxLineWidth(narrowTasksFooter); got > 60 {
		t.Fatalf("narrow tasks footer width = %d:\n%s", got, narrowTasksFooter)
	}

	model.Status["api"] = core.StatusFailed
	failedFooter := stripANSI(model.renderFooter(120))
	if !strings.Contains(strings.Join(strings.Fields(failedFooter), " "), "[R] failed") {
		t.Fatalf("failed footer should expose rerun failed shortcut:\n%s", failedFooter)
	}

	model.Status["api"] = core.StatusRunning
	model.Targets = append(model.Targets, core.Target{ID: "web", RelPath: "web", Selected: true})
	model.Status["web"] = core.StatusFailed
	activeFooter := stripANSI(model.renderFooter(120))
	if strings.Contains(strings.Join(strings.Fields(activeFooter), " "), "[R] failed") {
		t.Fatalf("active footer should hide rerun failed while work is active:\n%s", activeFooter)
	}
	if !strings.Contains(strings.Join(strings.Fields(activeFooter), " "), "[q] quit") {
		t.Fatalf("active footer should keep quit hint visible:\n%s", activeFooter)
	}

	filterModel := NewModel(Options{Theme: ansi16Theme(), Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	filterModel.Focus = FocusFilter
	filterFooter := stripANSI(filterModel.renderFooter(120))
	for _, want := range []string{"[type] fuzzy", "['] exact", "[left/right] edit", "[up/down] history", "[ctrl+u] clear", "[enter/esc] tasks", "[?] help"} {
		if !strings.Contains(strings.Join(strings.Fields(filterFooter), " "), want) {
			t.Fatalf("filter footer should contain %q:\n%s", want, filterFooter)
		}
	}
	compactFilterFooter := stripANSI(filterModel.renderFooter(80))
	for _, want := range []string{"[left/right] edit", "[up/down] hist", "[ctrl+u] clear", "[enter/esc] tasks", "[?] help"} {
		if !strings.Contains(strings.Join(strings.Fields(compactFilterFooter), " "), want) {
			t.Fatalf("compact filter footer should contain %q:\n%s", want, compactFilterFooter)
		}
	}
	if got := maxLineWidth(compactFilterFooter); got > 80 {
		t.Fatalf("compact filter footer width = %d:\n%s", got, compactFilterFooter)
	}
	filterModel.Focus = FocusTargets
	filterModel.Filter = "api"
	filteredTasksFooter := stripANSI(filterModel.renderFooter(120))
	if !strings.Contains(strings.Join(strings.Fields(filteredTasksFooter), " "), "[esc] clear filter") {
		t.Fatalf("filtered task footer should expose filter clearing shortcut:\n%s", filteredTasksFooter)
	}
	if !strings.Contains(strings.Join(strings.Fields(filteredTasksFooter), " "), "[space] select") {
		t.Fatalf("filtered task footer should preserve selection shortcut:\n%s", filteredTasksFooter)
	}

	historyModel := NewModel(Options{Theme: ansi16Theme(), Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	historyModel.ShowHistory = true
	emptyHistoryFooter := stripANSI(historyModel.renderFooter(120))
	normalizedEmptyHistoryFooter := strings.Join(strings.Fields(emptyHistoryFooter), " ")
	if !strings.Contains(normalizedEmptyHistoryFooter, "no run") || strings.Contains(normalizedEmptyHistoryFooter, "[enter] inspect") {
		t.Fatalf("empty history footer should not promise reuse:\n%s", emptyHistoryFooter)
	}
	historyModel.History = []string{"go test"}
	historyModel.HistoryTab = historyTabCommands
	historyFooter := stripANSI(historyModel.renderFooter(120))
	if !strings.Contains(strings.Join(strings.Fields(historyFooter), " "), "[enter] reuse") {
		t.Fatalf("history footer should expose reuse when selectable:\n%s", historyFooter)
	}
	for _, line := range strings.Split(ansi.Strip(historyModel.renderFooter(140)), "\n") {
		if got := lipgloss.Width(line); got != 140 {
			t.Fatalf("history footer line width = %d, want 140:\n%s", got, line)
		}
	}

	commandModel := NewModel(Options{Theme: ansi16Theme(), Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	commandModel.openCommandOverlay()
	commandFooter := stripANSI(commandModel.renderFooter(80))
	for _, want := range []string{"enter", "esc", "up/down", "?"} {
		if !strings.Contains(strings.Join(strings.Fields(commandFooter), " "), want) {
			t.Fatalf("compact command footer should contain %q:\n%s", want, commandFooter)
		}
	}
	narrowCommandFooter := stripANSI(commandModel.renderFooter(60))
	if strings.Contains(narrowCommandFooter, "~") {
		t.Fatalf("narrow command footer should not clip labels:\n%s", narrowCommandFooter)
	}
	if got := maxLineWidth(commandFooter); got > 80 {
		t.Fatalf("compact command footer width = %d:\n%s", got, commandFooter)
	}

	logsModel := NewModel(Options{Theme: ansi16Theme(), Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	logsModel.Focus = FocusLogs
	logsFooter := stripANSI(logsModel.renderFooter(80))
	for _, want := range []string{"pgup/pgdn", "f", "tab", "?", "q"} {
		if !strings.Contains(strings.Join(strings.Fields(logsFooter), " "), want) {
			t.Fatalf("compact logs footer should contain %q:\n%s", want, logsFooter)
		}
	}
	if got := maxLineWidth(logsFooter); got > 80 {
		t.Fatalf("compact logs footer width = %d:\n%s", got, logsFooter)
	}
}

func assertFooterColumnsAligned(t *testing.T, footer string) {
	t.Helper()
	lines := strings.Split(footer, "\n")
	if len(lines) != 3 {
		t.Fatalf("footer lines = %d, want 3:\n%s", len(lines), footer)
	}
	for _, group := range [][]string{
		{"Keymap", "Search", "Command"},
		{"History", "Panels", "Maximize"},
		{"Select", "Select All", "Fold"},
	} {
		column := footerTextColumn(lines[0], group[0])
		if column < 0 {
			t.Fatalf("missing %q in footer:\n%s", group[0], footer)
		}
		for i := 1; i < len(group); i++ {
			if got := footerTextColumn(lines[i], group[i]); got != column {
				t.Fatalf("footer column for %q = %d, want %d:\n%s", group[i], got, column, footer)
			}
		}
	}
	for _, group := range [][]string{
		{"?", "/", ":"},
		{"H", "tab", "z"},
		{"space", "a", "←/→"},
	} {
		column := footerTokenColumn(lines[0], group[0])
		if column < 0 {
			t.Fatalf("missing %q in footer:\n%s", group[0], footer)
		}
		for i := 1; i < len(group); i++ {
			if got := footerTokenColumn(lines[i], group[i]); got != column {
				t.Fatalf("footer key column for %q = %d, want %d:\n%s", group[i], got, column, footer)
			}
		}
	}
}

func footerTokenColumn(line string, token string) int {
	fields := strings.Fields(line)
	offset := 0
	for _, field := range fields {
		index := strings.Index(line[offset:], field)
		if index < 0 {
			return -1
		}
		offset += index
		if field == token {
			return offset
		}
		offset += len(field)
	}
	return -1
}

func footerTextColumn(line string, text string) int {
	index := strings.Index(line, text)
	if index < 0 {
		return -1
	}
	return lipgloss.Width(line[:index])
}

func TestFooterShortcutColorsUseThemeAndInheritedBackground(t *testing.T) {
	model := NewModel(Options{Theme: ansi16Theme(), Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	footer := model.renderFooter(80)

	for _, want := range []string{
		model.th.Text.Key.Render("[space]"),
		sgrPrefix(model.th.Text.Muted),
	} {
		if !strings.Contains(footer, want) {
			t.Fatalf("footer should contain ANSI sequence %q:\n%q", want, footer)
		}
	}
	if !model.th.Text.Key.GetBold() {
		t.Fatal("shortcut keys should be bold")
	}
	if containsANSIBackground(footer) {
		t.Fatalf("footer should inherit terminal background:\n%q", footer)
	}
}

func TestNonSelectionChromeInheritsTerminalBackground(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Theme: ansi16Theme()})
	model.Width = 100
	model.Height = 24
	model.Focus = FocusFilter

	views := map[string]string{
		"filter row":      strings.Join(model.directoryHead(100), "\n"),
		"footer":          model.renderFooter(100),
		"command overlay": commandBarView(model, 100),
	}
	model.Focus = FocusTargets
	model.RunError = "boom"
	views["error message"] = model.renderCounters(100)
	model.RunError = ""
	model.Notice = "saved"
	views["notice message"] = model.renderCounters(100)

	for name, rendered := range views {
		if containsANSIBackground(rendered) {
			t.Errorf("%s paints ANSI background: %q", name, rendered)
		}
	}
}

var ansiSGRPattern = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// containsANSIBackground reports whether value sets a background color. The
// components of an extended color (38/48/58 ; 2 ; r ; g ; b or ; 5 ; n) are
// skipped so they are not mistaken for basic background codes.
func containsANSIBackground(value string) bool {
	for _, match := range ansiSGRPattern.FindAllStringSubmatch(value, -1) {
		parameters := strings.Split(match[1], ";")
		for i := 0; i < len(parameters); i++ {
			code, err := strconv.Atoi(parameters[i])
			if err != nil {
				continue
			}
			if code == 48 || code >= 40 && code <= 47 || code >= 100 && code <= 107 {
				return true
			}
			if (code == 38 || code == 58) && i+1 < len(parameters) {
				switch parameters[i+1] {
				case "2":
					i += 4
				case "5":
					i += 2
				}
			}
		}
	}
	return false
}

func TestContainsANSIBackground(t *testing.T) {
	for _, test := range []struct {
		name  string
		value string
		want  bool
	}{
		{name: "foreground", value: "\x1b[38;2;196;181;253mtext\x1b[0m"},
		{name: "basic", value: "\x1b[44mtext\x1b[0m", want: true},
		{name: "bright", value: "\x1b[104mtext\x1b[0m", want: true},
		{name: "indexed", value: "\x1b[48;5;17mtext\x1b[0m", want: true},
		{name: "true color with bold", value: "\x1b[1;48;2;1;2;3mtext\x1b[0m", want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := containsANSIBackground(test.value); got != test.want {
				t.Fatalf("containsANSIBackground() = %t, want %t", got, test.want)
			}
		})
	}
}

func TestFooterBracketsRemainVisibleWithoutColor(t *testing.T) {
	model := NewModel(Options{Theme: monochromeTheme(), Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	footer := model.renderFooter(80)
	want := "[enter] run  [space] sel  [/] filter  [:] cmd  [tab] out  [?] help  [q] quit"
	if got := strings.TrimSpace(ansi.Strip(footer)); got != want {
		t.Fatalf("plain footer = %q, want %q", got, want)
	}
	if strings.Contains(footer, "[38;") || containsANSIBackground(footer) {
		t.Fatalf("monochrome footer should not emit color: %q", footer)
	}
}

func TestRerunFailedShortcutFeedback(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model, _ = updateKey(model, "R")
	if model.ConfirmRun {
		t.Fatal("R should not confirm when no failures exist")
	}
	if model.Notice != "no failed targets to rerun" {
		t.Fatalf("notice = %q", model.Notice)
	}

	model.Status["api"] = core.StatusFailed
	model, _ = updateKey(model, "R")
	if !model.ConfirmRun {
		t.Fatal("R should open confirmation when failures exist")
	}

	model = NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model.Status["api"] = core.StatusFailed
	model.Status["web"] = core.StatusQueued
	model, _ = updateKey(model, "R")
	if model.ConfirmRun {
		t.Fatal("R should not confirm while queued work exists")
	}
	if model.Notice != "finish or cancel active run before rerun failed" {
		t.Fatalf("notice = %q", model.Notice)
	}
}

func TestHelpMentionsPaletteCommands(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	help := stripANSI(strings.Join(model.helpRows(), "\n"))
	for _, want := range []string{"run", "options", "workers N|auto", "rerun-failed", "cancel", "cancel-all", "history"} {
		if !strings.Contains(help, want) {
			t.Fatalf("help should mention palette command %q:\n%s", want, help)
		}
	}
}

func TestHelpMentionsHistoryKeys(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	help := stripANSI(strings.Join(model.helpRows(), "\n"))
	for _, want := range []string{"2/H open history", "[/] switch runs/commands", "/ search active tab", "enter inspect run or logs", "R rerun historical failures"} {
		if !strings.Contains(help, want) {
			t.Fatalf("help should mention history key %q:\n%s", want, help)
		}
	}
}

func TestHelpRowsPutActiveContextFirst(t *testing.T) {
	targets := []core.Target{{ID: "api", RelPath: "api", Selected: true}}
	cases := []struct {
		name  string
		setup func(*Model)
		want  string
	}{
		{name: "tasks", want: "Tasks"},
		{name: "filter", setup: func(m *Model) { m.Focus = FocusFilter }, want: "Input and filter"},
		{name: "command", setup: func(m *Model) { m.Focus = FocusCommand }, want: "Input and filter"},
		{name: "output", setup: func(m *Model) { m.Focus = FocusLogs }, want: "Output"},
		{name: "palette", setup: func(m *Model) { m.ShowPalette = true }, want: "Palette"},
		{name: "options", setup: func(m *Model) { m.ShowOptions = true }, want: "Options"},
		{name: "history", setup: func(m *Model) { m.ShowHistory = true }, want: "History"},
		{name: "run", setup: func(m *Model) { m.Status["api"] = core.StatusRunning }, want: "Runs and status"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := NewModel(Options{Command: "test", Targets: targets})
			if tc.setup != nil {
				tc.setup(&model)
			}
			rows := strings.Split(stripANSI(strings.Join(model.helpRows(), "\n")), "\n")
			if len(rows) == 0 || rows[0] != tc.want {
				t.Fatalf("first help row = %q, want %q\n%s", rows[0], tc.want, strings.Join(rows, "\n"))
			}
		})
	}
}

func TestHelpRowsUseNarrowColumnLayout(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	rows := stripANSI(strings.Join(model.helpRows(80), "\n"))
	if got := maxLineWidth(rows); got > 76 {
		t.Fatalf("narrow help rows width = %d, want <= 76:\n%s", got, rows)
	}
}

func TestFooterReflectsActiveOverlay(t *testing.T) {
	model := NewModel(Options{Theme: ansi16Theme(), Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})

	model.ShowHelp = true
	helpFooter := stripANSI(model.renderFooter(120))
	normalizedHelpFooter := normalizeFooterText(helpFooter)
	for _, want := range []string{"[?] close", "[esc] close", "[2] history"} {
		if !strings.Contains(normalizedHelpFooter, want) {
			t.Fatalf("help footer should contain %q:\n%s", want, helpFooter)
		}
	}
	if strings.Contains(normalizedHelpFooter, "[space] select") {
		t.Fatalf("help footer should not show task actions:\n%s", helpFooter)
	}

	model.ShowHelp = false
	model.ShowPalette = true
	paletteFooter := stripANSI(model.renderFooter(120))
	normalizedPaletteFooter := normalizeFooterText(paletteFooter)
	for _, want := range []string{"[enter] choose", "[up/down] choose", "[ctrl+u] clear", "[esc] close"} {
		if !strings.Contains(normalizedPaletteFooter, want) {
			t.Fatalf("palette footer should contain %q:\n%s", want, paletteFooter)
		}
	}

	model.ShowPalette = false
	model.ShowHistory = true
	model.History = []string{"go test"}
	model.RunHistory = []history.RunEntry{{Command: "go test", Total: 1}}
	historyFooter := stripANSI(model.renderFooter(120))
	normalizedHistoryFooter := normalizeFooterText(historyFooter)
	for _, want := range []string{"[enter] inspect", "[r] reuse", "[R] rerun failed"} {
		if !strings.Contains(normalizedHistoryFooter, want) {
			t.Fatalf("history footer should contain %q:\n%s", want, historyFooter)
		}
	}

	model.ShowHistory = false
	model.ConfirmCancelAll = true
	cancelFooter := stripANSI(model.renderFooter(120))
	normalizedCancelFooter := normalizeFooterText(cancelFooter)
	for _, want := range []string{"[y] confirm", "[enter] confirm", "[n] cancel", "[esc] cancel"} {
		if !strings.Contains(normalizedCancelFooter, want) {
			t.Fatalf("cancel-all footer should contain %q:\n%s", want, cancelFooter)
		}
	}

	model.ConfirmCancelAll = false
	model.ConfirmQuit = true
	quitFooter := stripANSI(model.renderFooter(120))
	normalizedQuitFooter := normalizeFooterText(quitFooter)
	for _, want := range []string{"[tab] switch", "[enter] choose", "[y] quit", "[n] stay", "[esc] stay"} {
		if !strings.Contains(normalizedQuitFooter, want) {
			t.Fatalf("quit footer should contain %q:\n%s", want, quitFooter)
		}
	}
}

func TestQuestionMarkOpensHelpFromInputModes(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Command = "go test"
	model.Focus = FocusCommand
	model, _ = updateKey(model, "?")
	if !model.ShowHelp {
		t.Fatal("? should open help from command mode")
	}
	if model.Command != "go test" {
		t.Fatalf("command = %q, want unchanged", model.Command)
	}

	model = NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Focus = FocusFilter
	model.Filter = "api"
	model, _ = updateKey(model, "?")
	if !model.ShowHelp {
		t.Fatal("? should open help from filter mode")
	}
	if model.Filter != "api" {
		t.Fatalf("filter = %q, want unchanged", model.Filter)
	}
}

func TestQuestionMarkOpensHelpOverPaletteAndEscReturnsToPalette(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model, _ = updateCtrlKey(model, 'p')
	model, _ = updateKey(model, "h")
	model, _ = updateKey(model, "?")
	if !model.ShowHelp || !model.ShowPalette {
		t.Fatalf("help/palette = %v/%v, want both active", model.ShowHelp, model.ShowPalette)
	}
	if model.Palette != "h" {
		t.Fatalf("palette = %q, want unchanged", model.Palette)
	}
	model, _ = updateSpecialKey(model, tea.KeyEsc)
	if model.ShowHelp {
		t.Fatal("esc should close help")
	}
	if !model.ShowPalette {
		t.Fatal("esc from help over palette should keep palette open")
	}
}

func TestHelpOverHistoryDoesNotTriggerHiddenHistoryActions(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.History = []string{"go test ./...", "pnpm test"}
	model.RunHistory = []history.RunEntry{{Command: "go test ./...", Total: 1}, {Command: "pnpm test", Total: 1}}
	model, _ = updateKey(model, "H")
	model, _ = updateSpecialKey(model, tea.KeyDown)
	if model.HistoryPos != 1 {
		t.Fatalf("history pos = %d, want 1", model.HistoryPos)
	}

	model, _ = updateKey(model, "?")
	if !model.ShowHelp || !model.ShowHistory {
		t.Fatalf("help/history = %v/%v, want both active", model.ShowHelp, model.ShowHistory)
	}
	model, _ = updateSpecialKey(model, tea.KeyUp)
	if model.HistoryPos != 1 {
		t.Fatalf("hidden history should not move while help is open, pos = %d", model.HistoryPos)
	}
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.ShowHelp {
		t.Fatal("enter should close help")
	}
	if !model.ShowHistory {
		t.Fatal("history should remain open after closing help")
	}
	if model.Command != "echo ok" {
		t.Fatalf("enter in help should not reuse hidden history command, command = %q", model.Command)
	}
}

func TestHelpOverConfirmationDoesNotConfirmHiddenAction(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Status["api"] = core.StatusFailed
	model, _ = updateKey(model, "R")
	if !model.ConfirmRun {
		t.Fatal("R should open rerun confirmation")
	}
	model, _ = updateKey(model, "?")
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.ShowHelp {
		t.Fatal("enter should close help")
	}
	if !model.ConfirmRun {
		t.Fatal("confirmation should remain open after closing help")
	}
	if model.Running {
		t.Fatal("enter in help should not confirm hidden rerun")
	}
}

func TestZoomTogglesFocusedPanel(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model, _ = updateWindowSize(model, 100, 24)
	model, _ = updateKey(model, "z")
	if !model.Zoom || model.Notice != "zoom enabled" {
		t.Fatalf("zoom/notice = %v/%q", model.Zoom, model.Notice)
	}
	tasksZoom := stripANSI(model.View().Content)
	if strings.Contains(tasksZoom, "OUTPUT") {
		t.Fatalf("tasks zoom should hide output:\n%s", tasksZoom)
	}

	model.Focus = FocusLogs
	logsZoom := stripANSI(model.View().Content)
	if !strings.Contains(logsZoom, "OUTPUT") || strings.Contains(logsZoom, "TARGETS") {
		t.Fatalf("logs zoom should show only output:\n%s", logsZoom)
	}
	model, _ = updateKey(model, "z")
	if model.Zoom {
		t.Fatal("z should return to split view")
	}
}

func TestCompactModeUsesSingleFocusedPanel(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model, _ = updateWindowSize(model, 80, 24)
	tasks := stripANSI(model.View().Content)
	if strings.Contains(tasks, "OUTPUT") {
		t.Fatalf("compact tasks should hide output:\n%s", tasks)
	}
	model.Focus = FocusLogs
	output := stripANSI(model.View().Content)
	if !strings.Contains(output, "OUTPUT") || strings.Contains(output, "TARGETS") {
		t.Fatalf("compact logs should show only output:\n%s", output)
	}
}

func TestModelFilterTextLimitsVisibleCursor(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model, _ = updateKey(model, "/")
	model, _ = updateKey(model, "w")
	if model.Filter != "w" {
		t.Fatalf("filter = %q", model.Filter)
	}
	if model.Cursor != 1 {
		t.Fatalf("cursor = %d, want 1", model.Cursor)
	}
	if view := stripANSI(strings.Join(model.directoryHead(100), "\n")); !strings.Contains(view, "w") || model.filterCursor != 1 {
		t.Fatalf("filter focus should keep text and cursor position:\n%s", view)
	}
	model, _ = updateKey(model, " ")
	model, _ = updateKey(model, "x")
	model, _ = updateKey(model, "ctrl+w")
	if model.Filter != "w" {
		t.Fatalf("filter = %q, want w after ctrl+w", model.Filter)
	}
	model, _ = updateSpecialKey(model, tea.KeyBackspace)
	if model.Filter != "" {
		t.Fatalf("filter = %q", model.Filter)
	}
	model, _ = updateKey(model, "a")
	model, _ = updateKey(model, "p")
	model, _ = updateKey(model, "i")
	model.Targets[1].Selected = false
	model, _ = updateKey(model, "a")
	if !model.Targets[0].Selected {
		t.Fatal("visible api target should be selected")
	}
	if model.Targets[1].Selected {
		t.Fatal("hidden web target should stay unselected")
	}
	model, _ = updateKey(model, "ctrl+u")
	if model.Filter != "" {
		t.Fatalf("filter = %q, want cleared", model.Filter)
	}
	model, _ = updateSpecialKey(model, tea.KeyEsc)
	if model.Focus != FocusTargets {
		t.Fatal("escape should leave filter focus")
	}
}

func TestFilterInputEditsAtCursor(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
	}})
	model, _ = updateKey(model, "/")
	model = typeText(model, "api")

	model, _ = updateSpecialKey(model, tea.KeyLeft)
	model, _ = updateKey(model, "x")

	if model.Filter != "apxi" {
		t.Fatalf("filter = %q, want insertion at cursor", model.Filter)
	}
}

func TestFilterFocusArrowsNavigateFilterHistory(t *testing.T) {
	model := NewModel(Options{Theme: ansi16Theme(), Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
		{ID: "worker", RelPath: "worker", Selected: true},
	}})
	model, _ = updateKey(model, "/")
	model, _ = updateKey(model, "w")
	if model.Cursor != 1 {
		t.Fatalf("cursor = %d, want first match", model.Cursor)
	}
	model.filterHistory = []string{"worker", "web"}
	model, _ = updateSpecialKey(model, tea.KeyUp)
	if model.Filter != "worker" || model.Cursor != 2 {
		t.Fatalf("first history recall = filter %q cursor %d", model.Filter, model.Cursor)
	}
	model, _ = updateSpecialKey(model, tea.KeyUp)
	if model.Filter != "web" || model.Cursor != 1 {
		t.Fatalf("older history recall = filter %q cursor %d", model.Filter, model.Cursor)
	}
	footer := stripANSI(model.renderFooter(120))
	if !strings.Contains(normalizeFooterText(footer), "[up/down] history") {
		t.Fatalf("filter footer should mention arrow history navigation:\n%s", footer)
	}
}

func TestTargetFooterShortcutLabels(t *testing.T) {
	model := NewModel(Options{Theme: ansi16Theme(), Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true, Children: []string{"api/cmd"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Selected: true},
	}})
	footer := stripANSI(model.renderFooter(140))

	for _, want := range []string{"[space] select", "[f/r/o] status", "[/] filter", "[x] cancel", "[tab] output", "[?] help", "[q] quit"} {
		if !strings.Contains(normalizeFooterText(footer), want) {
			t.Fatalf("footer should contain %q:\n%s", want, footer)
		}
	}
	for _, hidden := range []string{"c Command", "a Toggle", "h/l Fold"} {
		if strings.Contains(footer, hidden) {
			t.Fatalf("footer should hide stale shortcut %q:\n%s", hidden, footer)
		}
	}
}

func normalizeFooterText(footer string) string {
	return strings.Join(strings.Fields(footer), " ")
}

func TestRunTopShowsPersistentRunContext(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true, Children: []string{"api/cmd"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Selected: true},
	}})
	model.Cursor = 1
	top := stripANSI(strings.Join(model.renderRunTop(140, 24), "\n"))
	for _, want := range []string{"1 Run", "2 History", "3 Options", "test", "parallel", "workers auto", "fail-fast off", "2 of 2 selected", "ready"} {
		if !strings.Contains(top, want) {
			t.Fatalf("run top should keep run context %q visible:\n%s", want, top)
		}
	}
	if got := strings.Count(top, "\n") + 1; got != model.runTopRows(140, 24) {
		t.Fatalf("run top rows = %d, want %d:\n%s", got, model.runTopRows(140, 24), top)
	}
}

func TestOverlaysUseFullPanelHeightWithoutRedundantRunContext(t *testing.T) {
	model := NewModel(Options{Command: "pnpm test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model, _ = updateWindowSize(model, 120, 40)
	model.ShowHelp = true

	view := stripANSI(model.View().Content)
	for _, want := range []string{"2/H open history", "[/] switch runs/commands", "/ search active tab"} {
		if !strings.Contains(view, want) {
			t.Fatalf("120x40 help should retain %q when overlay is open:\n%s", want, view)
		}
	}
	if lines := strings.Count(view, "\n") + 1; lines != 40 {
		t.Fatalf("overlay view lines = %d, want 40:\n%s", lines, view)
	}
}

func TestTargetsCardHeadGrowsOnlyWhileFiltering(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	if rows := model.directoryHead(80); len(rows) != 1 || strings.TrimSpace(stripANSI(rows[0])) != "" {
		t.Fatalf("resting head = %q, want one blank row", rows)
	}
	model, _ = updateKey(model, "/")
	if rows := model.directoryHead(80); len(rows) != 2 || len(rows) != model.directoryHeadRows() {
		t.Fatalf("filter head = %q, want the input and one blank row", rows)
	}
}

func TestFilterInputShowsPromptWithoutPlaceholder(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model, _ = updateKey(model, "/")

	empty := stripANSI(model.View().Content)
	if strings.Contains(empty, "<filter>") {
		t.Fatalf("empty filter input should not show a placeholder:\n%s", empty)
	}

	model, _ = updateKey(model, "a")
	model, _ = updateKey(model, "p")
	model, _ = updateKey(model, "i")
	filled := stripANSI(model.View().Content)
	if !strings.Contains(filled, "/ api") {
		t.Fatalf("filled filter input should show its prompt and text:\n%s", filled)
	}
}

func TestFilterInputDisplayGolden(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model, _ = updateKey(model, "/")
	empty := strings.TrimRight(stripANSI(model.commandInputValue()), " ")

	model, _ = updateKey(model, "a")
	model, _ = updateKey(model, "p")
	model, _ = updateKey(model, "i")
	filled := strings.TrimRight(stripANSI(model.commandInputValue()), " ")

	got := "empty:\n" + empty + "\n\nfilled:\n" + filled
	want, err := readGolden("testdata/TestFilterInputDisplayGolden.golden", got)
	if err != nil {
		t.Fatal(err)
	}
	if got != strings.TrimRight(string(want), "\n") {
		t.Fatalf("golden mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestOperatorLayoutUsesCompactPersistentChrome(t *testing.T) {
	model := NewModel(Options{Theme: ansi16Theme(), Command: "pnpm test", Workers: 4, Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model.Status["api"] = core.StatusRunning
	model.Status["web"] = core.StatusFailed

	prefix := stripANSI(strings.Join(model.renderRunTop(120, 24), "\n"))
	for _, want := range []string{"pnpm test", "parallel", "workers 4", "1 running", "1 failed"} {
		if !strings.Contains(prefix, want) {
			t.Fatalf("operator run context should contain %q:\n%s", want, prefix)
		}
	}

	footer := strings.Join(strings.Fields(stripANSI(model.renderFooter(120))), " ")
	if strings.Count(stripANSI(model.renderFooter(120)), "\n") != 0 {
		t.Fatalf("footer should use one row:\n%s", footer)
	}
	for _, want := range []string{"[space] select", "[f/r/o] status", "[/] filter", "[x] cancel", "[tab] output", "[?] help", "[q] quit"} {
		if !strings.Contains(footer, want) {
			t.Fatalf("compact footer should contain %q:\n%s", want, footer)
		}
	}
}

func TestOperatorLayoutPlacesRunSummaryBelowPanelsAndFitsWindow(t *testing.T) {
	model := NewModel(Options{Command: "pnpm test", Workers: 4, Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
		{ID: "worker", RelPath: "worker", Selected: true},
		{ID: "docs", RelPath: "docs", Selected: true},
	}})
	model.Status["api"] = core.StatusRunning
	model.Status["web"] = core.StatusQueued
	model.Status["worker"] = core.StatusSucceeded
	model.Status["docs"] = core.StatusFailed
	model, _ = updateWindowSize(model, 120, 32)

	view := stripANSI(model.View().Content)
	lines := strings.Split(view, "\n")
	if len(lines) != 32 {
		t.Fatalf("operator layout lines = %d, want 32:\n%s", len(lines), view)
	}
	summaryIndex := strings.Index(view, "1 running")
	for _, want := range []string{"1 running", "1 queued", "1 ok", "1 failed"} {
		if !strings.Contains(lines[model.panelTop()-2], want) {
			t.Fatalf("run summary should show %q above the cards:\n%s", want, view)
		}
	}
	if panelsIndex := strings.Index(view, "TARGETS"); summaryIndex < 0 || panelsIndex < summaryIndex {
		t.Fatalf("run summary should sit above the cards:\n%s", view)
	}
}

func TestCommandFocusAcceptsSlashAndSpace(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.openCommandOverlay()
	model, _ = updateKey(model, ".")
	model, _ = updateKey(model, "/")
	model, _ = updateKey(model, "s")
	model, _ = updateKey(model, "h")
	model, _ = updateKey(model, " ")
	model, _ = updateKey(model, "-")
	model, _ = updateKey(model, "c")
	if model.Command != "./sh -c" {
		t.Fatalf("command = %q", model.Command)
	}
	model, _ = updateKey(model, "ctrl+w")
	if model.Command != "./sh" {
		t.Fatalf("command = %q, want ./sh after ctrl+w", model.Command)
	}
	model, _ = updateKey(model, " ")
	model, _ = updateKey(model, "-")
	model, _ = updateKey(model, "c")
	if model.Focus != FocusCommand {
		t.Fatalf("focus = %v, want command", model.Focus)
	}
	if view := stripANSI(commandBarView(model, 100)); !strings.Contains(view, "./sh -c") {
		t.Fatalf("command overlay should show command input:\n%s", view)
	}
	if view := commandBarView(model, 100); model.commandCursor != len([]rune(model.Command)) {
		t.Fatalf("command overlay should show terminal cursor:\n%s", stripANSI(view))
	}
	model, _ = updateKey(model, "ctrl+u")
	if model.Command != "" {
		t.Fatalf("command = %q, want cleared", model.Command)
	}
	if model.Notice != "command cleared" {
		t.Fatalf("notice = %q, want command cleared", model.Notice)
	}
}

func TestCommandFocusShowsTrailingSpaceImmediately(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.openCommandOverlay()
	model = typeText(model, "echo")
	model, _ = updateSpecialKey(model, tea.KeySpace)

	view := commandBarView(model, 100)
	if !strings.Contains(stripANSI(view), "echo  ") || model.Command != "echo " || model.commandCursor != len([]rune(model.Command)) {
		t.Fatalf("command focus should show cursor after trailing space:\n%s", stripANSI(view))
	}
}

func TestCommandFocusNavigatesHistory(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.openCommandOverlay()
	model.History = []string{"go test ./...", "pnpm test"}
	model = typeText(model, "draft")

	model, _ = updateSpecialKey(model, tea.KeyUp)
	if model.Command != "go test ./..." {
		t.Fatalf("command = %q, want newest history", model.Command)
	}
	model, _ = updateSpecialKey(model, tea.KeyUp)
	if model.Command != "pnpm test" {
		t.Fatalf("command = %q, want older history", model.Command)
	}
	model, _ = updateSpecialKey(model, tea.KeyDown)
	if model.Command != "go test ./..." {
		t.Fatalf("command = %q, want newer history", model.Command)
	}
	model, _ = updateSpecialKey(model, tea.KeyDown)
	if model.Command != "draft" {
		t.Fatalf("command = %q, want restored draft", model.Command)
	}

	model, _ = updateSpecialKey(model, tea.KeyUp)
	model, _ = updateKey(model, "x")
	if model.CommandHistoryPos != -1 || model.Command != "go test ./...x" {
		t.Fatalf("history navigation should reset after edit, pos/command = %d/%q", model.CommandHistoryPos, model.Command)
	}
}

func TestCommandFocusSkipsDuplicateCommandsFromLegacyHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "commands.jsonl")
	legacy := []byte("{\"command\":\"go test ./...\",\"time\":\"2026-09-01T08:00:00Z\"}\n" +
		"{\"command\":\"pnpm test\",\"time\":\"2026-09-01T08:00:30Z\"}\n" +
		"{\"command\":\"go test ./...\",\"time\":\"2026-09-01T08:01:00Z\"}\n")
	if err := os.WriteFile(path, legacy, 0o600); err != nil {
		t.Fatal(err)
	}

	model := NewModel(Options{CommandHistoryPath: path})
	model.openCommandOverlay()
	model, _ = updateSpecialKey(model, tea.KeyUp)
	if model.Command != "go test ./..." {
		t.Fatalf("newest command = %q, want go test ./...", model.Command)
	}
	model, _ = updateSpecialKey(model, tea.KeyUp)
	if model.Command != "pnpm test" {
		t.Fatalf("older command = %q, want pnpm test", model.Command)
	}
	model, _ = updateSpecialKey(model, tea.KeyUp)
	if model.Command != "pnpm test" || model.CommandHistoryPos != 1 {
		t.Fatalf("history should stop after two unique commands, pos/command = %d/%q", model.CommandHistoryPos, model.Command)
	}
}

func TestCommandHistoryMovesRepeatedCommandToNewestPosition(t *testing.T) {
	model := NewModel(Options{})
	model.History = []string{"go test ./...", "pnpm test"}

	model.addHistory("pnpm test")

	if len(model.History) != 2 || model.History[0] != "pnpm test" || model.History[1] != "go test ./..." {
		t.Fatalf("history = %#v, want repeated command once in newest position", model.History)
	}
}

func TestCommandHistoryNavigationResetsOnRunStart(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.openCommandOverlay()
	model.History = []string{"go test ./..."}
	model = typeText(model, "draft")
	model, _ = updateSpecialKey(model, tea.KeyUp)
	if model.CommandHistoryPos != 0 {
		t.Fatalf("history pos = %d, want active navigation", model.CommandHistoryPos)
	}

	model, cmd := updateSpecialKey(model, tea.KeyEnter)
	if cmd == nil {
		t.Fatal("enter should start run")
	}
	if model.CommandHistoryPos != -1 || model.CommandDraft != "" {
		t.Fatalf("history navigation should reset on run start, pos/draft = %d/%q", model.CommandHistoryPos, model.CommandDraft)
	}
	model, _ = updateSpecialKey(model, tea.KeyDown)
	if model.Command != "go test ./..." {
		t.Fatalf("down after run start should not restore stale draft, command = %q", model.Command)
	}
}

func TestModelFilterKeepsParentContext(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true, Children: []string{"api/cmd"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model, _ = updateKey(model, "/")
	model, _ = updateKey(model, "c")
	model, _ = updateKey(model, "m")
	model, _ = updateKey(model, "d")

	view := stripANSI(strings.Join(model.renderDirectoryPanel(80, 12), "\n"))
	if strings.Count(view, "api") < 2 || !strings.Contains(view, "api/cmd") {
		t.Fatalf("filtered directory panel should keep parent context:\n%s", view)
	}
	if strings.Contains(view, "web") {
		t.Fatalf("filtered view should hide non-matching sibling:\n%s", view)
	}
	if model.Cursor != 1 {
		t.Fatalf("cursor = %d, want direct matching child", model.Cursor)
	}
	if panel := stripANSI(strings.Join(model.renderDirectoryPanel(80, 12), "\n")); !strings.Contains(panel, "1 of 3 shown") {
		t.Fatalf("directory panel should show filtered visible range:\n%s", panel)
	}
}

func TestFilterMatchNavigationSkipsContextParents(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true, Children: []string{"api/cmd", "api/pkg"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Selected: true},
		{ID: "api/pkg", RelPath: "api/pkg", ParentID: "api", Depth: 2, Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model, _ = updateKey(model, "/")
	model = typeText(model, "api/")
	if model.Cursor != 1 {
		t.Fatalf("cursor = %d, want first direct match", model.Cursor)
	}
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	model, _ = updateKey(model, "n")
	if model.Cursor != 2 {
		t.Fatalf("cursor = %d, want next direct match, skipping parent context", model.Cursor)
	}
	if panel := stripANSI(strings.Join(model.renderDirectoryPanel(80, 12), "\n")); !strings.Contains(panel, "2 of 4 shown") {
		t.Fatalf("directory panel should show filtered visible range:\n%s", panel)
	}
}

func TestFilterSupportsFuzzyAndExactModes(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true, Children: []string{"api/cmd"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model, _ = updateKey(model, "/")
	model = typeText(model, "acm")

	if model.Cursor != 1 {
		t.Fatalf("cursor = %d, want fuzzy child match", model.Cursor)
	}
	view := strings.Join(model.renderDirectoryPanel(80, 12), "\n")
	if !strings.Contains(stripANSI(view), "api/cmd") {
		t.Fatalf("fuzzy filter should reveal child with parent context:\n%s", stripANSI(view))
	}
	if !strings.Contains(view, "\x1b[") {
		t.Fatalf("fuzzy match should be highlighted:\n%s", view)
	}

	exact := NewModel(Options{Command: "test", Targets: model.Targets})
	exact.Filter = "'acm"
	exact.ensureCursorVisible()
	if matches := exact.matchingTargetIndexes(); len(matches) != 0 {
		t.Fatalf("exact filter should not use fuzzy matching, got %v", matches)
	}
	exactView := stripANSI(strings.Join(exact.renderDirectoryPanel(80, 10), "\n"))
	if !strings.Contains(exactView, "No matches for /'acm") {
		t.Fatalf("exact no-match state should mention exact query:\n%s", exactView)
	}
}

func TestTargetRegexFilterNavigatesAndSelectsDirectMatches(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true, Folded: true, Children: []string{"api/cmd", "api/pkg"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Selected: false},
		{ID: "api/pkg", RelPath: "api/pkg", ParentID: "api", Depth: 2, Selected: false},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model.Focus = FocusFilter
	model.Filter = `re:^api/(cmd|pkg)$`
	model.ensureCursorVisible()

	if matches := model.matchingTargetIndexes(); len(matches) != 2 || matches[0] != 1 || matches[1] != 2 {
		t.Fatalf("regex direct matches = %v, want [1 2]", matches)
	}
	plain := stripANSI(strings.Join(model.renderDirectoryPanel(80, 12), "\n"))
	for _, want := range []string{"api", "api/cmd", "api/pkg"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("regex filter should render direct matches and parent context %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "web") {
		t.Fatalf("regex filter should hide non-matches:\n%s", plain)
	}

	model.moveFilterMatch(1)
	if model.Cursor != 2 {
		t.Fatalf("cursor = %d, want second direct regex match", model.Cursor)
	}
	model.Focus = FocusTargets
	model.toggleAllSelected()
	if model.Targets[0].Selected || !model.Targets[1].Selected || !model.Targets[2].Selected || model.Targets[3].Selected {
		t.Fatalf("regex bulk selection should be exclusive to direct matches: %#v", model.Targets)
	}
}

func TestInvalidTargetRegexStaysInEditorAndShowsError(t *testing.T) {
	model := NewModel(Options{Theme: ansi16Theme(), Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Focus = FocusFilter
	model = typeText(model, `re:[`)

	if !strings.Contains(model.RunError, "invalid regex") {
		t.Fatalf("run error = %q, want invalid regex", model.RunError)
	}
	plain := stripANSI(strings.Join(model.renderDirectoryPanel(80, 10), "\n"))
	if !strings.Contains(plain, "Invalid regex") || !strings.Contains(plain, "missing closing ]") {
		t.Fatalf("invalid regex state should explain the error:\n%s", plain)
	}
	if rendered := strings.Join(model.renderDirectoryPanel(80, 10), "\n"); containsANSIBackground(rendered) {
		t.Fatalf("invalid regex state should not use background colors:\n%q", rendered)
	}

	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.Focus != FocusFilter || model.Filter != `re:[` {
		t.Fatalf("enter should keep invalid regex in editor, filter/focus = %q/%v", model.Filter, model.Focus)
	}
	model = typeText(model, "a]")
	if model.RunError != "" {
		t.Fatalf("valid edited regex should clear parse error, got %q", model.RunError)
	}
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.Focus != FocusTargets || model.Filter != `re:[a]` {
		t.Fatalf("fixed regex should activate, filter/focus = %q/%v", model.Filter, model.Focus)
	}

	model, _ = updateSpecialKey(model, tea.KeyEsc)
	if model.Focus != FocusTargets || model.Filter != "" || model.RunError != "" {
		t.Fatalf("escape should clear invalid regex, filter/focus/error = %q/%v/%q", model.Filter, model.Focus, model.RunError)
	}
}

func TestInvalidTargetRegexKeepsTabBehavior(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Focus = FocusFilter
	model = typeText(model, `re:[`)

	model, _ = updateSpecialKey(model, tea.KeyTab)
	if model.Focus != FocusTargets || model.Filter != `re:[` || !strings.Contains(model.RunError, "invalid regex") {
		t.Fatalf("tab should keep filter state while cycling focus, filter/focus/error = %q/%v/%q", model.Filter, model.Focus, model.RunError)
	}
}

func TestEmptyTargetRegexBehavesLikeEmptyFilter(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true, Folded: true, Children: []string{"api/cmd"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model.Focus = FocusFilter
	model.Filter = "re:"
	model.ensureCursorVisible()

	if got := model.visibleTargetIndexes(); len(got) != 2 || got[0] != 0 || got[1] != 2 {
		t.Fatalf("empty regex visible indexes = %v, want folded unfiltered view [0 2]", got)
	}
	if label := model.bulkSelectionLabel(); label != "select/unselect all" {
		t.Fatalf("empty regex bulk label = %q", label)
	}

	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.Filter != "" || model.Focus != FocusTargets {
		t.Fatalf("enter should normalize empty regex, filter/focus = %q/%v", model.Filter, model.Focus)
	}
}

func TestTargetRegexSyntaxDoesNotChangePaletteOrHistorySearch(t *testing.T) {
	model := NewModel(Options{})
	model.Palette = `re:^run$`
	if matches := model.filteredPaletteCommands(); len(matches) != 0 {
		t.Fatalf("palette should treat target regex prefix as fuzzy text: %#v", matches)
	}
	model.History = []string{"run"}
	model.HistoryFilter = `re:^run$`
	if matches := model.filteredHistoryCommands(); len(matches) != 0 {
		t.Fatalf("history should treat target regex prefix as fuzzy text: %#v", matches)
	}
}

func TestFilteredBulkSelectionIsExclusiveToMatches(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true, Children: []string{"api/cmd"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Selected: false},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model, _ = updateKey(model, "/")
	model = typeText(model, "cmd")
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	model, _ = updateKey(model, "a")

	if model.Targets[0].Selected {
		t.Fatal("context parent should be deselected by exclusive filtered selection")
	}
	if !model.Targets[1].Selected {
		t.Fatal("direct filtered match should be selected")
	}
	if model.Targets[2].Selected {
		t.Fatal("hidden sibling should be deselected by exclusive filtered selection")
	}
	if model.Notice != "selected 1 matching target(s); deselected 2 outside filter" {
		t.Fatalf("notice = %q", model.Notice)
	}

	model.Targets[0].Selected = true
	model, _ = updateKey(model, "a")
	for _, target := range model.Targets {
		if target.Selected {
			t.Fatalf("second a should deselect all targets, found %q selected", target.ID)
		}
	}
	if model.Notice != "deselected 2 target(s)" {
		t.Fatalf("notice = %q", model.Notice)
	}
}

func TestFilteredBulkSelectionDoesNothingWithoutMatches(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: false},
	}})
	model.Filter = "worker"

	model, _ = updateKey(model, "a")

	if !model.Targets[0].Selected || model.Targets[1].Selected {
		t.Fatalf("zero-match a should preserve selection: %#v", model.Targets)
	}
	if model.Notice != "no matching targets" {
		t.Fatalf("notice = %q", model.Notice)
	}
}

func TestFilterRevealsMatchesInsideFoldedParents(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true, Folded: true, Children: []string{"api/cmd"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model, _ = updateKey(model, "/")
	model = typeText(model, "cmd")

	view := stripANSI(strings.Join(model.renderDirectoryPanel(80, 12), "\n"))
	for _, want := range []string{"api", "api/cmd", "▾"} {
		if !strings.Contains(view, want) {
			t.Fatalf("filter should reveal folded match/context %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "▸") {
		t.Fatalf("fold marker should show effective expanded state while filtering:\n%s", view)
	}
	if model.Cursor != 1 {
		t.Fatalf("cursor = %d, want folded child match", model.Cursor)
	}
	if panel := stripANSI(strings.Join(model.renderDirectoryPanel(80, 12), "\n")); !strings.Contains(panel, "1 of 3 shown") {
		t.Fatalf("directory panel should include folded child match:\n%s", panel)
	}
}

func TestDirectoryPanelShowsFilterEmptyState(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
	}})
	model.Filter = "web"
	view := stripANSI(strings.Join(model.renderDirectoryPanel(80, 10), "\n"))
	for _, want := range []string{"No matches for /web", "fuzzy filter has no visible target", "edit query, ctrl+u clears filter, esc returns to tasks"} {
		if !strings.Contains(view, want) {
			t.Fatalf("empty filter state should contain %q:\n%s", want, view)
		}
	}

	model.Filter = "'web"
	view = stripANSI(strings.Join(model.renderDirectoryPanel(80, 10), "\n"))
	if !strings.Contains(view, "exact filter has no visible target") {
		t.Fatalf("exact empty filter state should explain exact mode:\n%s", view)
	}
}

func TestDirectoryPanelShowsNoTargetsOnboarding(t *testing.T) {
	model := NewModel(Options{Command: "test"})
	view := stripANSI(strings.Join(model.renderDirectoryPanel(80, 10), "\n"))
	for _, want := range []string{"No target directories found", "child directories", "project root"} {
		if !strings.Contains(view, want) {
			t.Fatalf("no-target onboarding should contain %q:\n%s", want, view)
		}
	}
}

func TestDirectoryPanelScrollsToCursor(t *testing.T) {
	targets := make([]core.Target, 0, 18)
	for i := 0; i < 18; i++ {
		id := "svc-" + string(rune('a'+i))
		targets = append(targets, core.Target{ID: id, RelPath: id, Selected: true})
	}
	model := NewModel(Options{Command: "test", Targets: targets})
	model, _ = updateWindowSize(model, 80, 20)
	for i := 0; i < 14; i++ {
		model, _ = updateSpecialKey(model, tea.KeyDown)
	}

	view := stripANSI(model.render())
	if !strings.Contains(view, "▌ ◆") || !strings.Contains(view, "svc-o") {
		t.Fatalf("directory panel should scroll focused row into view:\n%s", view)
	}
	if strings.Contains(view, "svc-a") {
		t.Fatalf("directory panel should scroll past first rows:\n%s", view)
	}
	for _, want := range []string{"18 of 18", model.th.Sym.Scroll(true, true)} {
		if !strings.Contains(view, want) {
			t.Fatalf("directory panel should show scroll marker %q:\n%s", want, view)
		}
	}
}

func TestDirectoryPanelShowsRangeWithoutScrollMarkersWhenFullyVisible(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	view := stripANSI(strings.Join(model.renderDirectoryPanel(80, 12), "\n"))
	if !strings.Contains(view, "2 of 2") || strings.ContainsAny(view, "↑↓↕") {
		t.Fatalf("directory panel should show full visible range:\n%s", view)
	}
}

func TestDirectoryPanelRangeMatchesRenderedRows(t *testing.T) {
	targets := make([]core.Target, 0, 8)
	for i := 0; i < 8; i++ {
		id := "svc-" + string(rune('a'+i))
		targets = append(targets, core.Target{ID: id, RelPath: id, Selected: true})
	}
	model := NewModel(Options{Command: "test", Targets: targets})
	view := stripANSI(strings.Join(model.renderDirectoryPanel(80, 8), "\n"))
	if !strings.Contains(view, "8 of 8 · 1-5 ↓") {
		t.Fatalf("directory panel range should match rendered target rows:\n%s", view)
	}
	if count := strings.Count(view, "svc-"); count != 5 {
		t.Fatalf("rendered target rows = %d, want 5:\n%s", count, view)
	}
}

func TestTargetsCardShowsColumnHeaderOnlyWithChanges(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})

	card := stripANSI(strings.Join(model.renderDirectoryPanel(80, 10), "\n"))
	for _, want := range []string{"TARGETS", "1 of 1", "/ filter", "api", "idle"} {
		if !strings.Contains(card, want) {
			t.Fatalf("targets card should contain %q:\n%s", want, card)
		}
	}
	for _, unwanted := range []string{"DIRECTORY", "STATUS", "RUN", "FOLD", "SEL"} {
		if strings.Contains(card, unwanted) {
			t.Fatalf("targets card should not label self-explanatory columns with %q:\n%s", unwanted, card)
		}
	}

	compact := stripANSI(model.taskHeader(80))
	for _, want := range []string{"DIRECTORY", "STATUS", "TIME"} {
		if !strings.Contains(compact, want) {
			t.Fatalf("changes header should contain %q:\n%s", want, compact)
		}
	}
	if got := maxLineWidth(compact); got > 80 {
		t.Fatalf("changes header width = %d:\n%s", got, compact)
	}
}

func TestTargetRowsAlignStatusAndTimeColumns(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "a-much-longer-name", RelPath: "a-much-longer-name"},
	}})
	now := time.Date(2026, 9, 8, 12, 0, 14, 0, time.UTC)
	model.now = func() time.Time { return now }
	model.Status["api"] = core.StatusRunning
	model.TargetStarted["api"] = now.Add(-3400 * time.Millisecond)
	model.Status["a-much-longer-name"] = core.StatusSucceeded
	model.TargetStarted["a-much-longer-name"] = now.Add(-13 * time.Second)
	model.TargetEnded["a-much-longer-name"] = now.Add(-1 * time.Second)
	const width = 60
	first := stripANSI(model.renderTargetRow(0, model.Targets[0], width))
	second := stripANSI(model.renderTargetRow(1, model.Targets[1], width))
	column := func(row, text string) int {
		index := strings.Index(row, text)
		if index < 0 {
			t.Fatalf("row should contain %q:\n%s", text, row)
		}
		return lipgloss.Width(row[:index])
	}
	if a, b := column(first, model.statusLabel(core.StatusRunning)), column(second, model.statusLabel(core.StatusSucceeded)); a != b {
		t.Fatalf("status columns = %d and %d\n%s\n%s", a, b, first, second)
	}
	if a, b := column(first, "3s")+len("3s"), column(second, "12s")+len("12s"); a != b {
		t.Fatalf("time columns should be right aligned, end at %d and %d\n%s\n%s", a, b, first, second)
	}
	if prefix := first[:strings.Index(first, model.statusLabel(core.StatusRunning))]; strings.ContainsAny(prefix, "●○") {
		t.Fatalf("target row should not include a status marker before the status column:\n%s", first)
	}
}

func TestTargetRowShowsLiveExecutionDuration(t *testing.T) {
	now := time.Date(2026, 9, 8, 12, 0, 4, 0, time.UTC)
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.now = func() time.Time { return now }
	model.Status["api"] = core.StatusRunning
	model.TargetStarted["api"] = now.Add(-3400 * time.Millisecond)

	row := stripANSI(model.renderTargetRow(0, model.Targets[0], 46))
	if !strings.Contains(row, "running") || !strings.Contains(row, "     3s") {
		t.Fatalf("running target should show live duration:\n%s", row)
	}
}

func TestTargetRowFreezesTerminalExecutionDuration(t *testing.T) {
	now := time.Date(2026, 9, 8, 12, 0, 20, 0, time.UTC)
	started := now.Add(-10 * time.Second)
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.now = func() time.Time { return now }
	model.Status["api"] = core.StatusSucceeded
	model.TargetStarted["api"] = started
	model.TargetEnded["api"] = started.Add(4 * time.Second)

	row := stripANSI(model.renderTargetRow(0, model.Targets[0], 46))
	if !strings.Contains(row, "ok") || !strings.Contains(row, "     4s") {
		t.Fatalf("completed target should show frozen duration:\n%s", row)
	}
	if strings.Contains(row, "10s") {
		t.Fatalf("completed target should not keep counting:\n%s", row)
	}
}

func TestTargetRowBoundsLongExecutionDuration(t *testing.T) {
	now := time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.now = func() time.Time { return now }
	model.Status["api"] = core.StatusRunning
	model.TargetStarted["api"] = now.Add(-1000 * time.Hour)

	const width = 38
	row := model.renderTargetRow(0, model.Targets[0], width)
	if got := lipgloss.Width(row); got != width {
		t.Fatalf("long duration row width = %d, want %d:\n%s", got, width, stripANSI(row))
	}
}

func TestTargetRowShowsMissingDurationForTargetsThatNeverStarted(t *testing.T) {
	for _, status := range []core.Status{core.StatusQueued, core.StatusSkipped} {
		t.Run(string(status), func(t *testing.T) {
			model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
			model.Status["api"] = status

			row := stripANSI(model.renderTargetRow(0, model.Targets[0], 46))
			if !strings.Contains(row, model.statusLabel(status)) || !strings.HasSuffix(row, "      —") {
				t.Fatalf("target that never started should show missing duration:\n%s", row)
			}
		})
	}
}

func TestTargetTreeUsesDepthIndentation(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Children: []string{"api/cmd", "api/pkg"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Children: []string{"api/cmd/foo"}},
		{ID: "api/cmd/foo", RelPath: "api/cmd/foo", ParentID: "api/cmd", Depth: 3},
		{ID: "api/pkg", RelPath: "api/pkg", ParentID: "api", Depth: 2},
	}})
	if got := model.treeGuidePlain(model.Targets[2]); got != "    " {
		t.Fatalf("depth-three target indentation = %q, want four spaces", got)
	}
	view := stripANSI(strings.Join(model.renderDirectoryPanel(80, 12), "\n"))
	if strings.ContainsAny(view, "├└") {
		t.Fatalf("target tree should use indentation without connector glyphs:\n%s", view)
	}
	if strings.ContainsAny(view, "📁📂") {
		t.Fatalf("target tree should not render folder icons:\n%s", view)
	}
}

func TestTargetRowsHighlightSelectedAndPartialSubtrees(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Children: []string{"api/cmd", "api/pkg"}},
		{ID: "api/cmd", RelPath: "api/cmd", ParentID: "api", Depth: 2, Selected: true},
		{ID: "api/pkg", RelPath: "api/pkg", ParentID: "api", Depth: 2},
		{ID: "web", RelPath: "web", Selected: true},
	}})

	partial := model.renderTargetRow(0, model.Targets[0], 70)
	selected := model.renderTargetRow(3, model.Targets[3], 70)
	if partial == stripANSI(partial) {
		t.Fatalf("partial subtree parent should be styled:\n%s", partial)
	}
	if selected == stripANSI(selected) {
		t.Fatalf("selected target row should be styled:\n%s", selected)
	}
}

func TestTargetRowsKeepSelectionHighlightUnderFocus(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})

	model.Cursor = 0
	focusedSelected := model.renderTargetRow(0, model.Targets[0], 70)
	model.Cursor = 1
	unfocusedSelected := model.renderTargetRow(0, model.Targets[0], 70)
	if focusedSelected == stripANSI(focusedSelected) {
		t.Fatalf("focused selected target should remain styled:\n%s", focusedSelected)
	}
	if !strings.Contains(focusedSelected, "\x1b[1;") && !strings.Contains(focusedSelected, "\x1b[1m") {
		t.Fatalf("focused selected target should keep selected emphasis:\n%q", focusedSelected)
	}
	if unfocusedSelected == stripANSI(unfocusedSelected) || !strings.Contains(stripANSI(unfocusedSelected), "◆") {
		t.Fatalf("unfocused selected target should keep explicit selected marker:\n%q", unfocusedSelected)
	}
	if strings.Contains(unfocusedSelected, sgrPrefix(model.th.Text.Success)+"◆") {
		t.Fatal("selected marker should not use success green")
	}
}

func TestTargetStatusColorsSurviveSelectionAndFocus(t *testing.T) {
	tests := []struct {
		name   string
		status core.Status
		tone   theme.Tone
	}{
		{name: "running", status: core.StatusRunning, tone: theme.ToneInfo},
		{name: "ok", status: core.StatusSucceeded, tone: theme.ToneSuccess},
		{name: "failed", status: core.StatusFailed, tone: theme.ToneError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := NewModel(Options{Command: "test", Targets: []core.Target{
				{ID: "focused", RelPath: "focused", Selected: true},
				{ID: "selected", RelPath: "selected", Selected: true},
			}})
			if got := model.statusView(tt.status).tone; got != tt.tone {
				t.Fatalf("%s tone = %v, want %v", tt.name, got, tt.tone)
			}
			want := model.renderRowStatus(tt.status)
			if !strings.HasPrefix(want, sgrPrefix(model.th.Tone(tt.tone, true))) || containsANSIBackground(want) {
				t.Fatalf("%s status should use its tone on the inherited background: %q", tt.name, want)
			}
			model.Status["focused"] = tt.status
			model.Status["selected"] = tt.status
			model.Cursor = 0

			for name, row := range map[string]string{
				"focused":  model.renderTargetRow(0, model.Targets[0], 70),
				"selected": model.renderTargetRow(1, model.Targets[1], 70),
			} {
				if !strings.Contains(row, want) {
					t.Fatalf("%s %s row missing semantic status rendering: %q", name, tt.name, row)
				}
			}
		})
	}
}

func TestNavigationHighlightDiffersFromSelectionHighlight(t *testing.T) {
	for _, th := range []*theme.Theme{theme.Default(), ansi16Theme()} {
		model := NewModel(Options{Theme: th, Command: "test", Targets: []core.Target{
			{ID: "api", RelPath: "api", Selected: true},
			{ID: "web", RelPath: "web"},
		}})
		model.Cursor = 1

		selected := model.renderTargetRow(0, model.Targets[0], 70)
		if containsANSIBackground(selected) {
			t.Fatalf("selection should not paint the row background:\n%q", selected)
		}
		current := model.renderTargetRow(1, model.Targets[1], 70)
		if th.Painted() {
			if !containsANSIBackground(current) || strings.Contains(current, "\x1b[7m") {
				t.Fatalf("navigation highlight should paint the current row:\n%q", current)
			}
		} else if !strings.HasPrefix(current, sgrPrefix(th.Text.Selection)) {
			t.Fatalf("navigation highlight should fill the current row with the selection style:\n%q", current)
		}
		if strings.Contains(selected, "\x1b[4m") || strings.Contains(selected, ";4m") {
			t.Fatalf("selected highlight should not use underline:\n%q", selected)
		}
	}
}

func TestFoldKeysDoNotAddMarkerToLeafTarget(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api"}}})

	model, _ = updateSpecialKey(model, tea.KeyLeft)
	if model.Targets[0].Folded {
		t.Fatalf("leaf target should not become folded: %#v", model.Targets[0])
	}
	row := stripANSI(model.renderTargetRow(0, model.Targets[0], 70))
	if strings.ContainsAny(row, "▸▾") {
		t.Fatalf("leaf target should not show fold marker:\n%s", row)
	}
}

func TestTargetTreeUsesDisclosureChevrons(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "expanded", RelPath: "expanded", Children: []string{"expanded/child"}},
		{ID: "expanded/child", RelPath: "expanded/child", ParentID: "expanded", Depth: 2},
		{ID: "folded", RelPath: "folded", Folded: true, Children: []string{"folded/child"}},
	}})
	view := stripANSI(strings.Join(model.renderDirectoryPanel(80, 12), "\n"))
	for _, want := range []string{"▾ expanded", "▸ folded", "expanded/child"} {
		if !strings.Contains(view, want) {
			t.Fatalf("target tree missing %q:\n%s", want, view)
		}
	}
}

func TestTargetRowsRenderIndependentCursorAndSelectionMarkers(t *testing.T) {
	model := NewModel(Options{Theme: ansi16Theme(), Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: false},
	}})
	model.Cursor = 0
	selected := stripANSI(model.renderTargetRow(0, model.Targets[0], 70))
	unselected := stripANSI(model.renderTargetRow(1, model.Targets[1], 70))

	if !strings.Contains(selected, "› ◆") {
		t.Fatalf("focused selected row should show cursor and selection independently:\n%s", selected)
	}
	if !strings.Contains(unselected, "  ◇") || strings.Contains(unselected, "›") {
		t.Fatalf("unfocused unselected row should show empty selection only:\n%s", unselected)
	}
}

func TestOverlaysTrapCancelKeys(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Status["api"] = core.StatusRunning
	model, _ = updateKey(model, "?")
	if !model.ShowHelp {
		t.Fatal("help should show")
	}
	model, _ = updateKey(model, "H")
	if !model.ShowHistory {
		t.Fatal("history should show")
	}
	model, _ = updateKey(model, "delete")
	if model.Status["api"] != core.StatusRunning {
		t.Fatalf("status = %s", model.Status["api"])
	}
	if model.Notice != "" {
		t.Fatalf("notice = %q, want no background cancellation", model.Notice)
	}
}

func TestModelCommandPaletteConfiguresExecution(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model, _ = updateCtrlKey(model, 'p')
	model = typeText(model, "HIST")
	if matches := model.filteredPaletteCommands(); len(matches) == 0 || matches[0].Name != "history" {
		t.Fatalf("palette should match case-insensitively: %#v", matches)
	}
	model.Palette = "rf"
	if matches := model.filteredPaletteCommands(); len(matches) == 0 || matches[0].Name != "rerun-failed" {
		t.Fatalf("palette should match commands fuzzily: %#v", matches)
	}
	model.Palette = "'rf"
	if matches := model.filteredPaletteCommands(); len(matches) != 0 {
		t.Fatalf("exact palette query should not use fuzzy matching: %#v", matches)
	}
	model, _ = updateSpecialKey(model, tea.KeyEsc)
	model, _ = updateCtrlKey(model, 'p')
	model, _ = updateKey(model, "q")
	if !model.ShowPalette || model.Palette != "q" {
		t.Fatalf("q should type inside command palette, show/palette = %v/%q", model.ShowPalette, model.Palette)
	}
	model, _ = updateSpecialKey(model, tea.KeyEsc)
	if model.ShowPalette {
		t.Fatal("escape should close command palette")
	}

	model, _ = runPaletteCommand(model, "command")
	if model.Focus != FocusCommand || !model.ShowCommand {
		t.Fatalf("palette command should open command overlay, focus/overlay = %v/%t", model.Focus, model.ShowCommand)
	}
	model, _ = updateSpecialKey(model, tea.KeyEsc)
	model.Focus = FocusTargets

	model, _ = runPaletteCommand(model, "workers")
	if model.RunError != "usage: workers N|auto" {
		t.Fatalf("run error = %q, want workers usage", model.RunError)
	}

	model, _ = runPaletteCommand(model, "workers nope")
	if model.RunError != "workers must be >= 1 or auto" {
		t.Fatalf("run error = %q, want workers value guidance", model.RunError)
	}

	model, _ = runPaletteCommand(model, "workers 1")
	if model.ShowPalette {
		t.Fatal("command palette should close after executing command")
	}
	if model.Workers != 1 || model.Mode != core.ModeParallel {
		t.Fatalf("workers/mode = %d/%s, want 1/parallel", model.Workers, model.Mode)
	}
	if model.Notice != "workers set to 1" {
		t.Fatalf("notice = %q", model.Notice)
	}

	model, _ = runPaletteCommand(model, "workers auto")
	if model.Workers != 0 || model.Mode != core.ModeParallel {
		t.Fatalf("workers/mode = %d/%s, want auto/parallel", model.Workers, model.Mode)
	}
	if model.Notice != "workers set to auto" {
		t.Fatalf("notice = %q", model.Notice)
	}

	model, _ = runPaletteCommand(model, "serial")
	if model.Workers != 0 || model.Mode != core.ModeSerial {
		t.Fatalf("workers/mode = %d/%s, want 0/serial", model.Workers, model.Mode)
	}

	model, _ = runPaletteCommand(model, "parallel")
	if model.Mode != core.ModeParallel {
		t.Fatalf("mode = %s, want parallel", model.Mode)
	}
}

func TestPaletteEnterNoMatchKeepsPaletteOpen(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model, _ = updateCtrlKey(model, 'p')
	model = typeText(model, "zzzz")
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if !model.ShowPalette {
		t.Fatal("no-match enter should keep palette open")
	}
	if model.RunError != "no palette command matches" {
		t.Fatalf("run error = %q", model.RunError)
	}
	view := stripANSI(model.View().Content)
	for _, want := range []string{"Command palette", "0 commands", "No command matches"} {
		if !strings.Contains(view, want) {
			t.Fatalf("palette no-match view should contain %q:\n%s", want, view)
		}
	}

	model, _ = updateSpecialKey(model, tea.KeyBackspace)
	if model.RunError != "" {
		t.Fatalf("editing palette should clear no-match error, got %q", model.RunError)
	}
}

func TestModelCommandPaletteRunsAndOpensOverlays(t *testing.T) {
	model := NewModel(Options{
		Command:  "echo ok",
		Targets:  []core.Target{{ID: "api", RelPath: "api", Selected: true}},
		startRun: fakeStart(&fakeActiveRun{}, nil),
	})
	model, cmd := runPaletteCommand(model, "run")
	if cmd == nil {
		t.Fatal(":run should start selected targets")
	}
	if !model.Running || model.Status["api"] != core.StatusQueued {
		t.Fatalf("running/status = %v/%s", model.Running, model.Status["api"])
	}

	model = NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Filter = "api"
	model, _ = runPaletteCommand(model, "clear-filter")
	if model.Filter != "" {
		t.Fatalf("filter = %q, want cleared", model.Filter)
	}

	model, _ = runPaletteCommand(model, "history")
	if !model.ShowHistory {
		t.Fatal(":history should open history overlay")
	}

	model = NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model, _ = runPaletteCommand(model, "hist")
	if !model.ShowHistory {
		t.Fatal(":hist should execute selected history suggestion")
	}

	model = NewModel(Options{Command: "echo ok", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model.Status["api"] = core.StatusFailed
	model.Status["web"] = core.StatusQueued
	model, _ = runPaletteCommand(model, "rerun-failed")
	if model.ConfirmRun {
		t.Fatal(":rerun-failed should wait until queued work is gone")
	}
}

func TestModelCommandPaletteCancelsSelectedTarget(t *testing.T) {
	model := NewModel(Options{Command: "sleep 10", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	run := &fakeActiveRun{cancelResults: [][]string{{"api"}}}
	model.Running = true
	model.Status["api"] = core.StatusRunning
	model.activeRun = run

	model, _ = runPaletteCommand(model, "cancel")
	if run.cancelCalls != 1 {
		t.Fatal(":cancel should call target cancel function")
	}
	if model.Status["api"] != core.StatusCancelled {
		t.Fatalf("status = %s, want cancelled", model.Status["api"])
	}
}

func TestCancelSelectedRequiresConfirmationForMultipleActiveTargets(t *testing.T) {
	model := NewModel(Options{Command: "sleep 10", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
		{ID: "docs", RelPath: "docs", Selected: false},
	}})
	run := &fakeActiveRun{cancelResults: [][]string{{"api", "web"}}}
	model.Running = true
	model.activeRun = run
	for _, target := range model.Targets {
		model.Status[target.ID] = core.StatusRunning
	}

	model, _ = updateKey(model, "x")
	if run.cancelCalls != 0 {
		t.Fatalf("x should wait for confirmation, calls = %d", run.cancelCalls)
	}
	view := stripANSI(model.View().Content)
	for _, want := range []string{"Cancel selected", "2 selected active targets will be cancelled.", "targets   api, web", "y Confirm", "n Keep running"} {
		if !strings.Contains(view, want) {
			t.Fatalf("selected cancellation confirmation should contain %q:\n%s", want, view)
		}
	}

	model, _ = updateKey(model, "y")
	if run.cancelCalls != 1 || model.Status["api"] != core.StatusCancelled || model.Status["web"] != core.StatusCancelled {
		t.Fatalf("confirmation should cancel selected active targets only: calls=%d statuses=%#v", run.cancelCalls, model.Status)
	}
	if model.Status["docs"] != core.StatusRunning {
		t.Fatalf("unselected target status = %s, want running", model.Status["docs"])
	}
}

func TestCancelSelectedConfirmationNeverFallsBackAfterAsyncCompletion(t *testing.T) {
	model := NewModel(Options{Command: "sleep 10", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
		{ID: "docs", RelPath: "docs"},
	}})
	run := &fakeActiveRun{cancelResults: [][]string{nil}}
	model.Running = true
	model.activeRun = run
	model.Status["api"] = core.StatusRunning
	model.Status["web"] = core.StatusRunning
	model.Status["docs"] = core.StatusRunning

	model, _ = updateKey(model, "x")
	model.Status["api"] = core.StatusSucceeded
	model.Status["web"] = core.StatusSucceeded
	model.Cursor = 2
	model, _ = updateKey(model, "y")

	if run.cancelCalls != 1 || model.Status["docs"] != core.StatusRunning {
		t.Fatalf("stale selected confirmation must not cancel focused unselected target: calls=%d status=%s", run.cancelCalls, model.Status["docs"])
	}
}

func TestModelCommandPaletteConfirmsCancelAll(t *testing.T) {
	model := NewModel(Options{Command: "sleep 10", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	run := &fakeActiveRun{cancelResults: [][]string{{"api", "web"}}}
	model.Running = true
	model.activeRun = run
	model.Status["api"] = core.StatusRunning
	model.Status["web"] = core.StatusQueued

	model, _ = runPaletteCommand(model, "cancel-all")
	if !model.ConfirmCancelAll {
		t.Fatal(":cancel-all should open confirmation while work is active")
	}
	if model.Status["api"] != core.StatusRunning || model.Status["web"] != core.StatusQueued {
		t.Fatalf(":cancel-all should wait for confirmation before cancelling: %#v", model.Status)
	}
	view := stripANSI(model.View().Content)
	for _, want := range []string{"Cancel all", "2 active targets will be cancelled.", "breakdown 1 running, 1 queued", "scope     running and queued targets only", "targets   api, web", "y Confirm", "n Keep running"} {
		if !strings.Contains(view, want) {
			t.Fatalf("cancel-all confirmation should contain %q:\n%s", want, view)
		}
	}

	model, _ = updateKey(model, "n")
	if run.cancelCalls != 0 || model.Status["api"] != core.StatusRunning || model.Status["web"] != core.StatusQueued {
		t.Fatalf("n should cancel confirmation only, calls/statuses = %d/%#v", run.cancelCalls, model.Status)
	}
	if model.Notice != "confirmation cancelled" {
		t.Fatalf("notice = %q", model.Notice)
	}
	model.ConfirmCancelAll = true
	model, _ = updateKey(model, "y")
	if run.cancelCalls != 1 {
		t.Fatal("confirming cancel-all should call cancelRun")
	}
	if model.ConfirmCancelAll {
		t.Fatal("confirmation should close after y")
	}
	if model.Status["api"] != core.StatusCancelled || model.Status["web"] != core.StatusCancelled {
		t.Fatalf("statuses = %#v, want all cancelled", model.Status)
	}
}

func TestActiveTargetSummaryTruncatesLongLists(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api"},
		{ID: "web", RelPath: "web"},
		{ID: "worker", RelPath: "worker"},
		{ID: "docs", RelPath: "docs"},
	}})
	for _, target := range model.Targets {
		model.Status[target.ID] = core.StatusQueued
	}
	if got := model.activeTargetSummary(80); got != "api, web, worker, +1 more" {
		t.Fatalf("summary = %q", got)
	}
	if got := model.activeTargetSummary(10); !strings.HasSuffix(got, "…") {
		t.Fatalf("short summary should truncate, got %q", got)
	}
}

func TestModelCommandPaletteSelectsFailedTargets(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: false},
		{ID: "worker", RelPath: "worker", Selected: true},
	}})
	model.Status["api"] = core.StatusSucceeded
	model.Status["web"] = core.StatusFailed
	model.Status["worker"] = core.StatusFailed

	model, _ = updateCtrlKey(model, 'p')
	model = typeText(model, "failed")
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.Targets[0].Selected || !model.Targets[1].Selected || !model.Targets[2].Selected {
		t.Fatalf("selected targets = %#v", model.Targets)
	}
	if model.Notice != "selected 2 failed target(s)" {
		t.Fatalf("notice = %q", model.Notice)
	}

	model = NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Status["api"] = core.StatusSucceeded
	model, _ = runPaletteCommand(model, "failed")
	if model.Targets[0].Selected {
		t.Fatal(":failed should clear selection when no target failed")
	}
	if model.Notice != "no failed targets to select" {
		t.Fatalf("notice = %q", model.Notice)
	}
}

func TestModelNavigationAndPreviewScrolling(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
		{ID: "worker", RelPath: "worker", Selected: true},
	}})
	model, _ = updateKey(model, "G")
	if model.Cursor != 2 {
		t.Fatalf("cursor = %d, want last target", model.Cursor)
	}
	model, _ = updateKey(model, "g")
	if model.Cursor != 0 {
		t.Fatalf("cursor = %d, want first target", model.Cursor)
	}

	model.Focus = FocusLogs
	model.LogFollow = true
	model.Logs["api"] = strings.Repeat("line\n", 80)
	model, _ = updateKey(model, "pagedown")
	if model.outputViewport.YOffset() != 5 {
		t.Fatalf("preview offset = %d, want 5", model.outputViewport.YOffset())
	}
	if model.LogFollow {
		t.Fatal("manual preview scroll should disable tail mode")
	}
	model, _ = updateKey(model, "f")
	if !model.LogFollow {
		t.Fatal("f should re-enable tail mode")
	}
}

func TestCtrlCShowsQuitConfirmationFromOverlay(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	run := &fakeActiveRun{cancelResults: [][]string{{"api"}}}
	model.Running = true
	model.ShowHelp = true
	model.activeRun = run
	model.Status["api"] = core.StatusRunning

	updated, cmd := model.Update(tea.KeyPressMsg(tea.Key{Code: 'c', Mod: tea.ModCtrl}))
	model = updated.(Model)
	if cmd != nil {
		t.Fatal("ctrl+c should wait for confirmation before quitting")
	}
	if !model.ConfirmQuit {
		t.Fatal("ctrl+c should show quit confirmation")
	}
	if !model.ConfirmQuitYes {
		t.Fatal("quit confirmation should default to Yes")
	}
	if model.ShowHelp {
		t.Fatal("ctrl+c should replace current overlay with quit confirmation")
	}
	if run.cancelCalls != 0 {
		t.Fatal("ctrl+c should not cancel before confirmation")
	}
	if model.Status["api"] != core.StatusRunning {
		t.Fatalf("status = %s", model.Status["api"])
	}

	updatedModel, cmd := updateKey(model, "n")
	model = updatedModel
	if cmd != nil {
		t.Fatal("n should close confirmation without quitting")
	}
	if model.ConfirmQuit {
		t.Fatal("n should close quit confirmation")
	}
	if run.cancelCalls != 0 {
		t.Fatal("n should not cancel active run")
	}
}

func TestQuitConfirmationUsesTabSelectedButtons(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.ConfirmQuit = true
	model.ConfirmQuitYes = true

	view := stripANSI(model.View().Content)
	for _, want := range []string{"Quit runny?", "Nothing is running.", "y Quit", "n Stay"} {
		if !strings.Contains(view, want) {
			t.Fatalf("quit confirmation should contain %q:\n%s", want, view)
		}
	}
	for _, unwanted := range []string{"Confirm before leaving", "active targets:", "confirm quit"} {
		if strings.Contains(view, unwanted) {
			t.Fatalf("quit confirmation should not contain %q:\n%s", unwanted, view)
		}
	}
	overlay := model.renderOverlay(120, 24)
	if got := maxLineWidth(stripANSI(overlay)); got > dialogMinWidth+theme.PanelChromeWidth {
		t.Fatalf("quit confirmation should fit its content, got %d:\n%s", got, stripANSI(overlay))
	}
	// The buttons are centered under the message.
	for _, line := range strings.Split(ansi.Strip(overlay), "\n") {
		if !strings.Contains(line, "y Quit") {
			continue
		}
		left := len(line) - len(strings.TrimLeft(line, " "))
		right := len(line) - len(strings.TrimRight(line, " "))
		if diff := left - right; diff < -1 || diff > 1 {
			t.Fatalf("quit buttons should be centered, margins %d and %d:\n%s", left, right, stripANSI(overlay))
		}
	}
	focused := model.th.Button("y Quit", theme.StateFocus, false)
	if !strings.Contains(overlay, strings.TrimSuffix(focused, "\x1b[m")) {
		t.Fatalf("quit confirmation should focus the selected choice: %q", overlay)
	}

	running := model
	running.Status["api"] = core.StatusRunning
	if danger := stripANSI(running.renderOverlay(120, 24)); !strings.Contains(danger, "1 target is still running.") || !strings.Contains(danger, "They will be cancelled.") {
		t.Fatalf("quit confirmation should warn about running targets:\n%s", danger)
	}
	delete(running.Status, "api")

	updated, cmd := updateKey(model, "tab")
	model = updated
	if cmd != nil {
		t.Fatal("tab should not quit")
	}
	if model.ConfirmQuitYes {
		t.Fatal("tab should move selection to No")
	}

	model.ConfirmQuit = true
	model.ConfirmQuitYes = true
	updated, cmd = updateKey(model, "enter")
	model = updated
	if cmd == nil {
		t.Fatal("enter on default Yes should quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("enter command = %T, want tea.QuitMsg", cmd())
	}
}

func TestQAlwaysShowsQuitConfirmation(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})

	updated, cmd := updateKey(model, "q")
	model = updated
	if cmd != nil || !model.ConfirmQuit || !model.ConfirmQuitYes {
		t.Fatalf("idle q should open quit confirmation on Yes, cmd=%v confirm=%v yes=%v", cmd, model.ConfirmQuit, model.ConfirmQuitYes)
	}

	model = NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Running = true
	model.Status["api"] = core.StatusRunning
	model, cmd = updateKey(model, "q")
	if cmd != nil || !model.ConfirmQuit || !model.ConfirmQuitYes {
		t.Fatalf("active q should open quit confirmation on Yes, cmd=%v confirm=%v yes=%v", cmd, model.ConfirmQuit, model.ConfirmQuitYes)
	}
}

func TestQRemainsTextInsideInputModes(t *testing.T) {
	model := NewModel(Options{Command: "echo ", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model, _ = updateKey(model, ":")
	model, cmd := updateKey(model, "q")
	if cmd != nil || model.Command != "echo q" || model.ConfirmQuit {
		t.Fatalf("command q should insert text, cmd=%v command=%q confirm=%v", cmd, model.Command, model.ConfirmQuit)
	}

	model, _ = updateSpecialKey(model, tea.KeyEsc)
	model, _ = updateKey(model, "/")
	model, cmd = updateKey(model, "q")
	if cmd != nil || model.Filter != "q" || model.ConfirmQuit {
		t.Fatalf("filter q should insert text, cmd=%v filter=%q confirm=%v", cmd, model.Filter, model.ConfirmQuit)
	}
}

func TestViewUsesAltScreenAndTUIPanels(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model.ShowHelp = true
	model, _ = updateWindowSize(model, 120, 32)

	view := model.View()
	if !view.AltScreen {
		t.Fatal("view should use alt screen")
	}
	plain := stripANSI(view.Content)
	for _, want := range []string{"Keymap", ": run command", "ctrl+p palette", "1/2/3 switch view", "ctrl+c quit", "del/x cancel selected"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("view content should contain %q:\n%s", want, plain)
		}
	}
	for _, want := range []string{"Runs and status", "spinner running", "◌ queued", "✗ failed", "⊘ cancelled"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("help should contain status legend %q:\n%s", want, plain)
		}
	}
}

func TestHelpBulkSelectionLabelFollowsFilter(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.ShowHelp = true
	model, _ = updateWindowSize(model, 120, 32)

	view := stripANSI(model.View().Content)
	if !strings.Contains(view, "a select/unselect all") {
		t.Fatalf("unfiltered help should describe all-target selection:\n%s", view)
	}
	if strings.Contains(view, "a select/unselect matches") {
		t.Fatalf("unfiltered help should not describe filtered selection:\n%s", view)
	}

	model.Filter = "api"
	view = stripANSI(model.View().Content)
	if !strings.Contains(view, "a select/unselect matches") {
		t.Fatalf("filtered help should describe matching-target selection:\n%s", view)
	}
	if strings.Contains(view, "a select/unselect all") {
		t.Fatalf("filtered help should not describe unfiltered selection:\n%s", view)
	}
}

func TestOverlaysAreCenteredAndStyled(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.ShowHelp = true
	model, _ = updateWindowSize(model, 120, 32)
	view := model.View().Content
	plain := stripANSI(view)
	if !strings.Contains(view, "\x1b[") {
		t.Fatal("overlay should include ANSI styling")
	}
	keymapOffset := -1
	for _, line := range strings.Split(plain, "\n") {
		if strings.Contains(line, "Keymap") {
			keymapOffset = strings.Index(line, "Keymap")
			break
		}
	}
	if keymapOffset <= 0 || keymapOffset > 40 {
		t.Fatalf("help overlay should be inset and centered, got offset %d:\n%s", keymapOffset, plain)
	}
	if got := maxLineWidth(view); got > 120 {
		t.Fatalf("help overlay width = %d, want <= 120\n%s", got, plain)
	}

	model.ShowHelp = false
	model.ShowPalette = true
	model.Palette = "hist"
	palette := stripANSI(model.View().Content)
	for _, want := range []string{"Command palette", ": hist", "history", "1 command"} {
		if !strings.Contains(palette, want) {
			t.Fatalf("palette overlay should contain %q:\n%s", want, palette)
		}
	}
}

func TestPaletteRowsShowMatchCountAndNoMatchGuidance(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.ShowPalette = true
	model.Palette = "run"
	rows := stripANSI(strings.Join(model.paletteRows(72), "\n"))
	for _, want := range []string{": run", "rerun-failed", "run selected targets"} {
		if !strings.Contains(rows, want) {
			t.Fatalf("palette rows should contain %q:\n%s", want, rows)
		}
	}
	model.Palette = ""
	paletteRows := model.paletteRows(72)
	rows = stripANSI(strings.Join(paletteRows, "\n"))
	if got, want := len(paletteRows), 2+len(paletteCommands); got != want {
		t.Fatalf("palette rows = %d, want %d with every command:\n%s", got, want, rows)
	}
	for _, command := range paletteCommands {
		if !strings.Contains(rows, command.Description) {
			t.Fatalf("palette rows should contain %q:\n%s", command.Description, rows)
		}
	}
	if strings.Contains(rows, "more command(s)") {
		t.Fatalf("full palette should not show a truncation hint:\n%s", rows)
	}

	model.Palette = "rf"
	renderedRows := strings.Join(model.paletteRows(72), "\n")
	if !strings.Contains(stripANSI(renderedRows), "rerun-failed") {
		t.Fatalf("fuzzy palette rows should include rerun-failed:\n%s", stripANSI(renderedRows))
	}
	if !strings.Contains(renderedRows, "\x1b[") {
		t.Fatalf("fuzzy palette rows should highlight matches:\n%s", renderedRows)
	}

	model.Palette = "zzzz"
	rows = stripANSI(strings.Join(model.paletteRows(72), "\n"))
	for _, want := range []string{"No command matches", "backspace or ctrl+u to edit"} {
		if !strings.Contains(rows, want) {
			t.Fatalf("no-match palette rows should contain %q:\n%s", want, rows)
		}
	}
}

func TestPaletteOverlayShowsEveryCommandAtStandardSize(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.ShowPalette = true
	model, _ = updateWindowSize(model, 80, 24)

	view := stripANSI(model.View().Content)
	for _, command := range paletteCommands {
		if !strings.Contains(view, command.Description) {
			t.Fatalf("palette overlay should contain %q at 80x24:\n%s", command.Description, view)
		}
	}
	if strings.Contains(view, "more command(s)") {
		t.Fatalf("full palette overlay should not show a truncation hint:\n%s", view)
	}
}

func TestOverlayPreservesMainPanelsBehindPopup(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.ShowHelp = true
	model, _ = updateWindowSize(model, 100, 24)

	view := stripANSI(model.View().Content)
	if !strings.Contains(view, "Keymap") {
		t.Fatalf("help overlay should render:\n%s", view)
	}
	for _, want := range []string{"runny", "❯ test"} {
		if !strings.Contains(view, want) {
			t.Fatalf("overlay should preserve background content %q:\n%s", want, view)
		}
	}
	if lines := strings.Count(view, "\n") + 1; lines > 24 {
		t.Fatalf("overlay should keep screen bounded, lines = %d:\n%s", lines, view)
	}
}

func TestPaletteOverlayKeepsEveryRowAtFullWidth(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.ShowPalette = true
	model, _ = updateWindowSize(model, 120, 33)

	panelHeight, leftWidth, rightWidth := model.panelDimensions(120, 33)
	area := model.renderPanelArea(120, panelHeight, leftWidth, rightWidth)
	composed := strings.Split(theme.Overlay(area, model.renderOverlay(120, panelHeight), 120), "\n")
	if len(composed) != panelHeight {
		t.Fatalf("composed rows = %d, want %d", len(composed), panelHeight)
	}
	for i, line := range composed {
		if got := theme.Width(line); got != 120 {
			t.Fatalf("row %d is %d cells wide, want 120\n%s", i, got, stripANSI(strings.Join(composed, "\n")))
		}
	}
}

func TestOverlaysStayBoundedAtMinimumSize(t *testing.T) {
	base := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	base.History = []string{"go test ./...", "pnpm test", "make test", "cargo test", "pytest", "zig build test", "npm run lint"}
	base.RunHistory = []history.RunEntry{
		{Command: "go test ./...", Total: 3, Succeeded: 2, Failed: 1},
		{Command: "pnpm test", Total: 2, Succeeded: 2},
	}

	cases := []struct {
		name  string
		setup func(*Model)
		want  string
	}{
		{name: "help", setup: func(m *Model) { m.ShowHelp = true }, want: "Keymap"},
		{name: "history", setup: func(m *Model) { m.ShowHistory = true }, want: "History"},
		{name: "palette", setup: func(m *Model) { m.ShowPalette = true }, want: "Command palette"},
		{name: "options", setup: func(m *Model) { m.ShowOptions = true }, want: "SETTINGS"},
		{name: "command", setup: func(m *Model) { m.openCommandOverlay() }, want: "❯ test"},
		{name: "confirm", setup: func(m *Model) { m.ConfirmRun = true }, want: "Rerun failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := base
			tc.setup(&model)
			model, _ = updateWindowSize(model, 60, 20)
			view := stripANSI(model.View().Content)
			if !strings.Contains(view, tc.want) {
				t.Fatalf("overlay should contain %q:\n%s", tc.want, view)
			}
			if lines := strings.Count(view, "\n") + 1; lines > 20 {
				t.Fatalf("%s overlay should fit minimum height, lines = %d:\n%s", tc.name, lines, view)
			}
			if got := maxLineWidth(view); got > 60 {
				t.Fatalf("%s overlay max width = %d:\n%s", tc.name, got, view)
			}
		})
	}
}

func TestViewShowsMinimumSizeGate(t *testing.T) {
	for _, size := range []struct {
		width  int
		height int
	}{
		{59, 24},
		{100, 19},
	} {
		model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
		model, _ = updateWindowSize(model, size.width, size.height)
		view := stripANSI(model.View().Content)
		if !strings.Contains(view, "Terminal too small") {
			t.Fatalf("%dx%d should show minimum-size gate:\n%s", size.width, size.height, view)
		}
		if got := maxLineWidth(view); got > size.width {
			t.Fatalf("%dx%d line width = %d:\n%s", size.width, size.height, got, view)
		}
		if lines := strings.Count(view, "\n") + 1; lines > size.height {
			t.Fatalf("%dx%d line count = %d:\n%s", size.width, size.height, lines, view)
		}
	}
}

func TestViewBeautifulDashboardGolden(t *testing.T) {
	now := time.Date(2026, 9, 8, 12, 0, 4, 0, time.UTC)
	model := NewModel(Options{Command: "pnpm test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true, Children: []string{"api/cmd"}},
		{ID: "api/cmd", RelPath: "api/cmd", Selected: true, ParentID: "api", Depth: 2},
		{ID: "web", RelPath: "web", Selected: false},
		{ID: "worker", RelPath: "worker", Selected: true},
	}})
	model.Status["api"] = core.StatusRunning
	model.Status["api/cmd"] = core.StatusQueued
	model.Status["web"] = core.StatusSkipped
	model.Status["worker"] = core.StatusFailed
	model.now = func() time.Time { return now }
	model.TargetStarted["api"] = now.Add(-3400 * time.Millisecond)
	model.TargetStarted["worker"] = now.Add(-640 * time.Millisecond)
	model.TargetEnded["worker"] = now
	model, _ = updateWindowSize(model, 100, 26)

	view := model.View()
	if !strings.Contains(view.Content, "\x1b[") {
		t.Fatal("dashboard should include ANSI styling")
	}
	if width := maxLineWidth(view.Content); width > 100 {
		t.Fatalf("max line width = %d, want <= 100\n%s", width, stripANSI(view.Content))
	}

	got := stripANSI(view.Content)
	want, err := readGolden("testdata/TestViewBeautifulDashboardGolden.golden", got)
	if err != nil {
		t.Fatal(err)
	}
	if got != strings.TrimRight(string(want), "\n") {
		t.Fatalf("golden mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestViewResponsiveWidths(t *testing.T) {
	for _, width := range []int{60, 80, 100, 120} {
		model := NewModel(Options{Command: "go test ./...", Targets: []core.Target{
			{ID: "api", RelPath: "api", Selected: true, Children: []string{"api/internal/very-long-child-name"}},
			{ID: "api/internal/very-long-child-name", RelPath: "api/internal/very-long-child-name", ParentID: "api", Depth: 2, Selected: true},
			{ID: "web", RelPath: "web", Selected: true},
		}})
		model.Logs["api"] = strings.Repeat("long output line with useful context\n", 6)
		model.Status["api"] = core.StatusRunning
		model, _ = updateWindowSize(model, width, 24)
		if got := maxLineWidth(model.View().Content); got > width {
			t.Fatalf("width %d rendered line width = %d\n%s", width, got, stripANSI(model.View().Content))
		}
	}
}

func TestViewKeepsLongOutputPanelTitleWithinTerminal(t *testing.T) {
	for _, width := range []int{60, 80, 100, 120} {
		model := NewModel(Options{Command: "printf ok", Targets: []core.Target{{
			ID:       "checkout-api",
			RelPath:  "services/payments/checkout-api",
			Selected: true,
		}}})
		model.Focus = FocusLogs
		model.Logs["checkout-api"] = "ok\n"
		model, _ = updateWindowSize(model, width, 24)

		if got := maxLineWidth(model.View().Content); got > width {
			t.Errorf("width %d rendered line width = %d", width, got)
		}
	}
}

func TestRunContextPersistsCommandScopeAndExecutionModeAtBreakpoints(t *testing.T) {
	for _, test := range []struct {
		width int
		want  []string
	}{
		{width: 120, want: []string{"go test ./...", "2 of 3", "parallel", "workers 2", "fail-fast off"}},
		{width: 100, want: []string{"go test ./...", "2 of 3", "parallel", "workers 2", "fail-fast off"}},
		{width: 80, want: []string{"go test ./...", "2 of 3", "parallel", "workers 2"}},
		{width: 60, want: []string{"go test ./...", "2 of 3", "parallel/2"}},
	} {
		t.Run(fmt.Sprintf("width_%d", test.width), func(t *testing.T) {
			model := NewModel(Options{Command: "go test ./...", Workers: 2, Targets: []core.Target{
				{ID: "api", RelPath: "api", Selected: true},
				{ID: "docs", RelPath: "docs", Selected: false},
				{ID: "web", RelPath: "web", Selected: true},
			}})
			model, _ = updateWindowSize(model, test.width, 24)
			view := stripANSI(model.View().Content)
			for _, want := range test.want {
				if !strings.Contains(view, want) {
					t.Fatalf("%d-column view should contain %q:\n%s", test.width, want, view)
				}
			}
		})
	}
}

func TestRunContextKeepsScopeVisibleWhenCommandIsLong(t *testing.T) {
	model := NewModel(Options{Command: strings.Repeat("very-long-command ", 12), Mode: core.ModeSerial, Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: false},
	}})
	model, _ = updateWindowSize(model, 60, 24)
	bar := stripANSI(commandBarView(model, 60))
	for _, want := range []string{"very-long-command", "…", "serial/1"} {
		if !strings.Contains(bar, want) {
			t.Fatalf("long command should preserve %q in the command bar:\n%s", want, bar)
		}
	}
	if got := lipgloss.Width(bar); got > 60 || strings.Contains(bar, "\n") {
		t.Fatalf("command bar = %d cells, want one row of at most 60:\n%s", got, bar)
	}
	if view := stripANSI(model.View().Content); !strings.Contains(view, "1 of 2") {
		t.Fatalf("long command should keep the selection visible:\n%s", view)
	}
}

func TestPersistentRunContextKeepsViewHeightBounded(t *testing.T) {
	for _, size := range []struct {
		width  int
		height int
	}{{120, 40}, {100, 30}, {99, 30}, {60, 24}} {
		model := NewModel(Options{Command: "go test ./...", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
		model, _ = updateWindowSize(model, size.width, size.height)
		view := stripANSI(model.View().Content)
		if got := strings.Count(view, "\n") + 1; got > size.height {
			t.Fatalf("%dx%d rendered %d rows:\n%s", size.width, size.height, got, view)
		}
	}
}

func TestOperatorLayoutUsesSinglePaneAtSixtyColumns(t *testing.T) {
	model := NewModel(Options{Command: "go test ./...", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Logs["api"] = "live output\n"
	model.Status["api"] = core.StatusRunning
	model, _ = updateWindowSize(model, 60, 24)

	tasks := stripANSI(model.View().Content)
	if strings.Contains(tasks, "Terminal too small") || !strings.Contains(tasks, "TARGETS") || strings.Contains(tasks, "OUTPUT") {
		t.Fatalf("60-column tasks view should use one usable pane:\n%s", tasks)
	}
	if got := maxLineWidth(tasks); got > 60 {
		t.Fatalf("60-column tasks width = %d:\n%s", got, tasks)
	}

	model, _ = updateSpecialKey(model, tea.KeyTab)
	output := stripANSI(model.View().Content)
	if !strings.Contains(output, "OUTPUT  api") || !strings.Contains(output, "live output") || strings.Contains(output, "TARGETS") {
		t.Fatalf("Tab should switch 60-column view to Output:\n%s", output)
	}

	model, _ = updateWindowSize(model, 59, 24)
	if view := stripANSI(model.View().Content); !strings.Contains(view, "needs 60x20") {
		t.Fatalf("59 columns should show minimum-size gate:\n%s", view)
	}
}

func TestOperatorLayoutSplitsTasksAndOutput(t *testing.T) {
	panelHeight, tasksWidth, outputWidth := NewModel(Options{}).panelDimensions(120, 32)
	if panelHeight <= 0 {
		t.Fatalf("panel height = %d, want positive", panelHeight)
	}
	if tasksWidth != 55 || outputWidth != 63 {
		t.Fatalf("panel widths = %d/%d, want 55/63 for the default 46/54 split", tasksWidth, outputWidth)
	}
}

func TestOperatorLayoutBreakpointUsesSinglePaneBelowOneHundred(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model, _ = updateWindowSize(model, 99, 24)
	if view := stripANSI(model.View().Content); strings.Contains(view, "OUTPUT") {
		t.Fatalf("99 columns should use single-pane tasks view:\n%s", view)
	}
	model, _ = updateWindowSize(model, 100, 24)
	if view := stripANSI(model.View().Content); !strings.Contains(view, "OUTPUT") {
		t.Fatalf("100 columns should restore split view:\n%s", view)
	}
}

func TestOutputPanelShowsOnlyCommandOutput(t *testing.T) {
	model := NewModel(Options{Command: "go test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Status["api"] = core.StatusFailed
	model.Logs["api"] = "ok line\nexit status 1\n"
	model.TargetStarted["api"] = time.Date(2026, 7, 3, 14, 5, 6, 0, time.Local)
	model, _ = updateWindowSize(model, 90, 24)
	view := model.renderLogPanel(72, 16)
	rendered := strings.Join(view, "\n")
	plain := stripANSI(rendered)
	for _, want := range []string{"OUTPUT  api", "failed", "2 lines · follow on", "ok line", "exit status 1"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("output panel should contain %q:\n%s", want, plain)
		}
	}
	for _, unwanted := range []string{"Command to run", "14:05:06", "go test", "1 │", "2 │", "Output ("} {
		if strings.Contains(plain, unwanted) {
			t.Fatalf("output panel should not contain %q:\n%s", unwanted, plain)
		}
	}
	if !strings.Contains(rendered, "\x1b[") {
		t.Fatalf("output panel should style logs:\n%s", rendered)
	}
}

func TestOutputPanelIsEmptyBeforeCommandWritesOutput(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	view := strings.Join(model.renderLogPanel(72, 18), "\n")
	plain := stripANSI(view)
	for _, unwanted := range []string{"Command to run", "--:--:--", "(not set)", "Output (empty)", "No output yet."} {
		if strings.Contains(plain, unwanted) {
			t.Fatalf("empty output panel should not contain %q:\n%s", unwanted, plain)
		}
	}
}

func TestOutputPanelStaysEmptyForRunningCommandUntilOutputArrives(t *testing.T) {
	model := NewModel(Options{Command: "go test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})

	model.Status["api"] = core.StatusQueued
	view := stripANSI(strings.Join(model.renderLogPanel(72, 18), "\n"))
	for _, unwanted := range []string{"Waiting for worker slot.", "Use :workers N", "del/x to cancel", "go test"} {
		if strings.Contains(view, unwanted) {
			t.Fatalf("queued output panel should not contain %q:\n%s", unwanted, view)
		}
	}

	model.Status["api"] = core.StatusRunning
	view = stripANSI(strings.Join(model.renderLogPanel(72, 18), "\n"))
	for _, unwanted := range []string{"Running. Output appears here", "Press f to toggle tail", "del/x to cancel this target", "go test"} {
		if strings.Contains(view, unwanted) {
			t.Fatalf("running output panel should not contain %q:\n%s", unwanted, view)
		}
	}
}

func TestRunOutputEventUpdatesRunningTarget(t *testing.T) {
	target := core.Target{ID: "api", RelPath: "api", Selected: true}
	model := NewModel(Options{Targets: []core.Target{target}})
	model.Running = true
	model.Status["api"] = core.StatusRunning
	model.activeRun = &fakeActiveRun{}

	updated, next := model.Update(runEventMsg{event: targetEvent(
		runpkg.EventTargetOutputChanged, target, core.StatusRunning, "live stdout\nlive stderr\n", "",
	)})
	model = updated.(Model)

	if model.Logs["api"] != "live stdout\nlive stderr\n" {
		t.Fatalf("api logs = %q", model.Logs["api"])
	}
	if next == nil {
		t.Fatal("output event should keep waiting for target stream")
	}
}

func TestRunOutputEventProjectsBoundedLiveOutput(t *testing.T) {
	target := core.Target{ID: "api", RelPath: "api", Selected: true}
	model := NewModel(Options{Targets: []core.Target{target}})
	output := runpkg.TruncatedOutputMarker + strings.Repeat("x", runpkg.MaxOutputBytes)

	updated, _ := model.Update(runEventMsg{event: runpkg.Event{
		Kind: runpkg.EventTargetOutputChanged,
		Target: &runpkg.TargetSnapshot{
			Target:          target,
			Status:          core.StatusRunning,
			OutputTail:      output,
			OutputTruncated: true,
		},
	}})
	got := updated.(Model).Logs["api"]

	if !strings.HasPrefix(got, runpkg.TruncatedOutputMarker) {
		t.Fatalf("live output prefix = %q", got[:min(len(got), len(runpkg.TruncatedOutputMarker))])
	}
	if len(got) != len(runpkg.TruncatedOutputMarker)+runpkg.MaxOutputBytes {
		t.Fatalf("live output length = %d", len(got))
	}
}

func TestRunOutputMessageFollowsTailAndPreservesManualScroll(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Status["api"] = core.StatusRunning
	lines := make([]string, 20)
	for i := range lines {
		lines[i] = fmt.Sprintf("line-%02d", i+1)
	}

	firstOutput := strings.Join(lines, "\n") + "\n"
	updated, _ := model.Update(runEventMsg{event: targetEvent(
		runpkg.EventTargetOutputChanged, model.Targets[0], core.StatusRunning, firstOutput, "",
	)})
	model = updated.(Model)
	view := strings.Join(model.renderOutputLines("api", 80, 4), "\n")
	if !strings.Contains(view, "line-20") || strings.Contains(view, "line-01") {
		t.Fatalf("tail view did not follow live output:\n%s", view)
	}

	model.LogFollow = false
	model.syncOutputViewport()
	model.outputViewport.SetYOffset(2)
	updated, _ = model.Update(runEventMsg{event: targetEvent(
		runpkg.EventTargetOutputChanged, model.Targets[0], core.StatusRunning, firstOutput+"line-21\n", "",
	)})
	model = updated.(Model)
	if model.outputViewport.YOffset() != 2 {
		t.Fatalf("manual preview offset = %d, want 2", model.outputViewport.YOffset())
	}
	view = strings.Join(model.renderOutputLines("api", 80, 4), "\n")
	if !strings.Contains(view, "line-03") || strings.Contains(view, "line-21") {
		t.Fatalf("manual scroll moved after live output:\n%s", view)
	}
}

func TestOutputViewportWrapsTerraformPlanLinesWithoutTruncation(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api"}}})
	planLine := "\x1b[32mmodule.network.aws_security_group_rule.allow_https_from_private_networks[\"10.0.0.0/8\"]\x1b[0m"
	model.Logs["api"] = planLine

	rows := model.renderOutputLines("api", 24, 10)
	if len(rows) < 2 {
		t.Fatalf("rendered rows = %d, want wrapped output", len(rows))
	}
	var reconstructed strings.Builder
	for _, row := range rows {
		reconstructed.WriteString(stripANSI(row))
	}
	if got, want := reconstructed.String(), stripANSI(planLine); got != want {
		t.Fatalf("wrapped output = %q, want %q", got, want)
	}
}

func TestPreviewOutputRangeShowsManualScroll(t *testing.T) {
	model := NewModel(Options{Command: "go test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Logs["api"] = strings.Join([]string{
		"line-01", "line-02", "line-03", "line-04", "line-05", "line-06", "line-07", "line-08",
		"line-09", "line-10", "line-11", "line-12", "line-13", "line-14", "line-15",
		"line-16", "line-17", "line-18", "line-19", "line-20",
	}, "\n")
	model.LogFollow = false
	model.syncOutputViewport()
	model.outputViewport.SetYOffset(2)

	view := stripANSI(strings.Join(model.renderLogPanel(52, 18), "\n"))
	for _, want := range []string{"line-03", "line-17"} {
		if !strings.Contains(view, want) {
			t.Fatalf("output panel should contain %q:\n%s", want, view)
		}
	}
	for _, unwanted := range []string{"Output (", "1 │", "3 │", "18 │", "line-01", "line-18"} {
		if strings.Contains(view, unwanted) {
			t.Fatalf("output panel should not contain %q:\n%s", unwanted, view)
		}
	}
}

func TestPreviewTailShowsTailForCompletedLongLogs(t *testing.T) {
	model := NewModel(Options{Command: "go test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Status["api"] = core.StatusFailed
	model.Logs["api"] = strings.Join([]string{
		"line-01", "line-02", "line-03", "line-04", "line-05", "line-06", "line-07", "line-08",
		"line-09", "line-10", "line-11", "line-12", "line-13", "line-14", "line-15",
		"line-16", "line-17", "line-18", "line-19", "line-20",
	}, "\n")
	model.LogFollow = true

	view := stripANSI(strings.Join(model.renderLogPanel(52, 18), "\n"))
	for _, want := range []string{"line-06", "line-20"} {
		if !strings.Contains(view, want) {
			t.Fatalf("completed output tail should show tail %q:\n%s", want, view)
		}
	}
	for _, unwanted := range []string{"Output (", "5 │ line-05", "line-01", "line-05"} {
		if strings.Contains(view, unwanted) {
			t.Fatalf("completed output tail should not contain %q:\n%s", unwanted, view)
		}
	}
}

func TestRunningDashboardAndTaskActivityIndicators(t *testing.T) {
	model := NewModel(Options{Command: "go test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
		{ID: "worker", RelPath: "worker", Selected: true},
	}})
	model.Running = true
	model.Status["api"] = core.StatusRunning
	model.Status["web"] = core.StatusQueued
	model.Status["worker"] = core.StatusFailed
	dashboard := stripANSI(model.renderCounters(120))
	for _, want := range []string{"1 running", "◌ 1 queued", "✗ 1 failed"} {
		if !strings.Contains(dashboard, want) {
			t.Fatalf("dashboard should show %q:\n%s", want, dashboard)
		}
	}
	rows := stripANSI(strings.Join(model.renderDirectoryPanel(80, 12), "\n"))
	for _, want := range []string{"◆", "running", "queued", "failed"} {
		if !strings.Contains(rows, want) {
			t.Fatalf("task rows should contain activity marker %q:\n%s", want, rows)
		}
	}
}

func TestStatusRailStructurePersistsAcrossLifecycle(t *testing.T) {
	model := NewModel(Options{Command: "go test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web"},
	}})
	model, _ = updateWindowSize(model, 120, 24)

	tests := []struct {
		name    string
		prepare func(*Model)
		want    []string
	}{
		{name: "initial", want: []string{"1 of 2 selected", "ready"}},
		{
			name: "selection notice",
			prepare: func(m *Model) {
				m.Targets[1].Selected = true
				m.Notice = "selected 2 target(s)"
			},
			want: []string{"2 of 2 selected", "• selected 2 target(s)"},
		},
		{
			name: "running notice",
			prepare: func(m *Model) {
				m.Status["api"] = core.StatusRunning
				m.Status["web"] = core.StatusQueued
				m.Notice = "started 2 target(s)"
			},
			want: []string{"1 running", "◌ 1 queued", "• started 2 target(s)"},
		},
		{
			name: "complete warning",
			prepare: func(m *Model) {
				m.Status["api"] = core.StatusSucceeded
				m.Status["web"] = core.StatusFailed
				m.Notice = "run complete: 1 ok, 1 failed, 0 cancelled"
			},
			want: []string{"✓ 1 ok", "✗ 1 failed", "• run complete: 1 ok, 1 failed, 0 cancelled"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			current := model
			if test.prepare != nil {
				test.prepare(&current)
			}
			for _, width := range []int{120, 80} {
				dashboard := stripANSI(current.renderCounters(width))
				for _, want := range test.want {
					if !strings.Contains(dashboard, want) {
						t.Fatalf("status rail at %d columns should contain %q:\n%s", width, want, dashboard)
					}
				}
				if got := maxLineWidth(dashboard); got > width {
					t.Fatalf("status rail width = %d, want at most %d:\n%s", got, width, dashboard)
				}
			}
		})
	}
}

func TestDashboardShowsStatusCountsWithoutProgressChrome(t *testing.T) {
	targets := make([]core.Target, 0, 24)
	for i := 0; i < 24; i++ {
		id := "target-" + strconv.Itoa(i)
		targets = append(targets, core.Target{ID: id, RelPath: id, Selected: i < 9})
	}
	model := NewModel(Options{Command: "go test", Targets: targets})
	for _, target := range model.Targets[:9] {
		model.Status[target.ID] = core.StatusSucceeded
	}

	dashboard := stripANSI(model.renderCounters(120))
	if !strings.Contains(dashboard, "✓ 9 ok") || !strings.Contains(dashboard, "ready") {
		t.Fatalf("dashboard should show status count and run state:\n%s", dashboard)
	}
	if strings.Contains(dashboard, "%") || strings.Contains(dashboard, "progress") {
		t.Fatalf("dashboard should omit progress chrome:\n%s", dashboard)
	}
}

func TestDashboardShowsCompletedRunDuration(t *testing.T) {
	started := time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Status["api"] = core.StatusSucceeded
	model.RunStarted = started
	model.RunEnded = started.Add(12*time.Second + 400*time.Millisecond)

	dashboard := stripANSI(model.renderCounters(80))
	if !strings.Contains(dashboard, "· 12s") {
		t.Fatalf("completed dashboard should show run duration:\n%s", dashboard)
	}
}

func TestStartingRunClearsPreviousExecutionTimes(t *testing.T) {
	target := core.Target{ID: "api", RelPath: "api", Selected: true}
	run := &fakeActiveRun{}
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{target}, startRun: fakeStart(run, nil)})
	model.TargetStarted["api"] = time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	model.TargetEnded["api"] = time.Date(2026, 9, 8, 12, 0, 2, 0, time.UTC)
	model.RunStarted = time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	model.RunEnded = time.Date(2026, 9, 8, 12, 0, 3, 0, time.UTC)

	model, _ = updateSpecialKey(model, tea.KeyEnter)

	if !model.TargetStarted["api"].IsZero() || !model.TargetEnded["api"].IsZero() {
		t.Fatalf("target execution times were not reset: started=%s ended=%s", model.TargetStarted["api"], model.TargetEnded["api"])
	}
	if !model.RunStarted.IsZero() || !model.RunEnded.IsZero() {
		t.Fatalf("run execution times were not reset: started=%s ended=%s", model.RunStarted, model.RunEnded)
	}
}

func TestModelProjectsRunLifecycle(t *testing.T) {
	targets := []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}
	run := &fakeActiveRun{}
	var spec runpkg.Spec
	model := NewModel(Options{Command: "echo ok", Targets: targets, startRun: fakeStart(run, &spec)})

	updated, cmd := updateSpecialKey(model, tea.KeyEnter)
	model = updated
	if cmd == nil {
		t.Fatal("enter should start a run")
	}
	if !model.Running {
		t.Fatal("model should be running")
	}
	if model.Status["api"] != core.StatusQueued || model.Status["web"] != core.StatusQueued {
		t.Fatalf("statuses = %#v", model.Status)
	}
	if spec.Command != "echo ok" || len(spec.Targets) != 2 {
		t.Fatalf("run spec = %#v", spec)
	}

	for _, event := range []runpkg.Event{
		targetEvent(runpkg.EventTargetStarted, targets[0], core.StatusRunning, "", ""),
		targetEvent(runpkg.EventTargetFinished, targets[0], core.StatusSucceeded, "api ok\n", ""),
		targetEvent(runpkg.EventTargetStarted, targets[1], core.StatusRunning, "", ""),
		targetEvent(runpkg.EventTargetFinished, targets[1], core.StatusFailed, "web bad\n", "exit status 1"),
		completedEvent("run-1", "echo ok",
			runpkg.TargetSnapshot{Target: targets[0], Status: core.StatusSucceeded, OutputTail: "api ok\n"},
			runpkg.TargetSnapshot{Target: targets[1], Status: core.StatusFailed, OutputTail: "web bad\n", Error: "exit status 1"},
		),
	} {
		updated, _ := model.Update(runEventMsg{event: event})
		model = updated.(Model)
	}
	if model.Running {
		t.Fatal("model should stop running after results")
	}
	if model.Status["api"] != core.StatusSucceeded || model.Status["web"] != core.StatusFailed {
		t.Fatalf("statuses = %#v", model.Status)
	}
	if model.Notice != "run complete: 1 ok, 1 failed, 0 cancelled · press R to rerun failed" {
		t.Fatalf("notice = %q", model.Notice)
	}
	if !strings.Contains(model.Logs["web"], "web bad") || !strings.Contains(model.Logs["web"], "exit status 1") {
		t.Fatalf("web logs = %q", model.Logs["web"])
	}
}

func TestModelProjectsTargetAndRunExecutionTimes(t *testing.T) {
	target := core.Target{ID: "api", RelPath: "api", Selected: true}
	started := time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	ended := started.Add(2*time.Second + 400*time.Millisecond)
	model := NewModel(Options{Targets: []core.Target{target}})

	startedEvent := runpkg.Event{
		Kind: runpkg.EventTargetStarted,
		Run:  runpkg.Snapshot{Started: started},
		Target: &runpkg.TargetSnapshot{
			Target:  target,
			Status:  core.StatusRunning,
			Started: started,
		},
	}
	updated, _ := model.Update(runEventMsg{event: startedEvent})
	model = updated.(Model)

	completedEvent := runpkg.Event{
		Kind: runpkg.EventCompleted,
		Run: runpkg.Snapshot{
			Started: started,
			Ended:   ended,
			Targets: []runpkg.TargetSnapshot{{
				Target:  target,
				Status:  core.StatusSucceeded,
				Started: started,
				Ended:   ended,
			}},
		},
	}
	updated, _ = model.Update(runEventMsg{event: completedEvent})
	model = updated.(Model)

	if model.TargetStarted["api"] != started || model.TargetEnded["api"] != ended {
		t.Fatalf("target times = %s/%s, want %s/%s", model.TargetStarted["api"], model.TargetEnded["api"], started, ended)
	}
	if model.RunStarted != started || model.RunEnded != ended {
		t.Fatalf("run times = %s/%s, want %s/%s", model.RunStarted, model.RunEnded, started, ended)
	}
}

func TestRunEventCommandStreamsBeforeCompletion(t *testing.T) {
	target := core.Target{ID: "api", RelPath: "api", Selected: true}
	run := &fakeActiveRun{events: []runpkg.Event{
		targetEvent(runpkg.EventTargetOutputChanged, target, core.StatusRunning, "live output\n", ""),
		targetEvent(runpkg.EventTargetFinished, target, core.StatusSucceeded, "live output\n", ""),
		completedEvent("run-1", "echo ok", runpkg.TargetSnapshot{Target: target, Status: core.StatusSucceeded, OutputTail: "live output\n"}),
	}}
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{target}, startRun: fakeStart(run, nil)})
	model.Running = true
	model.activeRun = run

	msg := waitForRunEvent(context.Background(), run)()
	updated, next := model.Update(msg)
	model = updated.(Model)
	if model.Logs[target.ID] != "live output\n" {
		t.Fatalf("live logs = %q", model.Logs[target.ID])
	}
	if next == nil {
		t.Fatal("live output should schedule next stream read")
	}

	for next != nil {
		updated, next = model.Update(next())
		model = updated.(Model)
	}
	if model.Logs[target.ID] != "live output\n" {
		t.Fatalf("final logs duplicated streamed output: %q", model.Logs[target.ID])
	}
}

func TestRunCompletionPreservesStreamedOutputAndDeduplicatesError(t *testing.T) {
	target := core.Target{ID: "api", RelPath: "api", Selected: true}
	model := NewModel(Options{Targets: []core.Target{target}})
	model.Running = true
	model.Status[target.ID] = core.StatusRunning
	model.Logs[target.ID] = "live output\nexit status 1\n"

	updated, _ := model.Update(runEventMsg{event: targetEvent(
		runpkg.EventTargetFinished,
		target,
		core.StatusFailed,
		"live output\nexit status 1\n",
		"exit status 1",
	)})
	model = updated.(Model)

	if model.Logs[target.ID] != "live output\nexit status 1\n" {
		t.Fatalf("final logs = %q", model.Logs[target.ID])
	}
}

func TestCommandEnterFocusesTasksWhenRunStarts(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
	}})
	model.openCommandOverlay()

	updated, cmd := updateSpecialKey(model, tea.KeyEnter)

	if cmd == nil {
		t.Fatal("enter should start a run")
	}
	if updated.Focus != FocusTargets {
		t.Fatalf("focus = %v, want tasks after starting run", updated.Focus)
	}
}

func TestCommandEnterFocusesTasksWhenNoTargetIsSelected(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: false},
	}})
	model.openCommandOverlay()

	updated, cmd := updateSpecialKey(model, tea.KeyEnter)

	if cmd != nil {
		t.Fatal("enter should not start a run without selected targets")
	}
	if updated.Focus != FocusTargets {
		t.Fatalf("focus = %v, want tasks when no target is selected", updated.Focus)
	}
	if updated.RunError != "no selected targets; press a to select/unselect all" {
		t.Fatalf("run error = %q", updated.RunError)
	}
}

func TestModelStartErrorLeavesRunUnaccepted(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
	}, startRun: func(context.Context, runpkg.Spec) (activeRun, error) {
		return nil, errors.New("runner setup failed")
	}})

	updated, cmd := updateSpecialKey(model, tea.KeyEnter)
	model = updated

	if cmd != nil {
		t.Fatal("start error should not schedule command")
	}
	if model.Status["api"] != core.StatusIdle {
		t.Fatalf("api status = %s, want idle", model.Status["api"])
	}
	if model.Running {
		t.Fatal("rejected run should not be running")
	}
	if !strings.Contains(model.RunError, "runner setup failed") {
		t.Fatalf("run error = %q", model.RunError)
	}
	if len(model.RunHistory) != 0 {
		t.Fatalf("run history = %#v, want no unaccepted run", model.RunHistory)
	}
}

func TestModelPassesFailFastAndProjectsFinalOutcomes(t *testing.T) {
	targets := []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
		{ID: "worker", RelPath: "worker", Selected: true},
	}
	run := &fakeActiveRun{}
	var spec runpkg.Spec
	model := NewModel(Options{
		Command:  "echo ok",
		Workers:  1,
		FailFast: true,
		Targets:  targets,
		startRun: fakeStart(run, &spec),
	})

	updated, _ := updateSpecialKey(model, tea.KeyEnter)
	model = updated
	if !spec.FailFast || spec.Workers != 1 {
		t.Fatalf("run spec = %#v", spec)
	}
	event := completedEvent("run-1", "echo ok",
		runpkg.TargetSnapshot{Target: targets[0], Status: core.StatusFailed, Error: "exit status 1"},
		runpkg.TargetSnapshot{Target: targets[1], Status: core.StatusCancelled},
		runpkg.TargetSnapshot{Target: targets[2], Status: core.StatusCancelled},
	)
	updatedModel, _ := model.Update(runEventMsg{event: event})
	model = updatedModel.(Model)
	if model.Status["api"] != core.StatusFailed ||
		model.Status["web"] != core.StatusCancelled ||
		model.Status["worker"] != core.StatusCancelled {
		t.Fatalf("fail-fast statuses = %#v", model.Status)
	}
	if model.Running || model.hasActiveRuns() {
		t.Fatalf("run should be terminal, running/active = %t/%t", model.Running, model.hasActiveRuns())
	}
	if len(model.RunHistory) != 1 {
		t.Fatalf("run history = %#v, want one terminal run", model.RunHistory)
	}
	summary := model.RunHistory[0]
	if summary.Total != 3 || summary.Failed != 1 || summary.Cancelled != 2 || summary.Succeeded != 0 {
		t.Fatalf("run totals = %#v, want one failure and two cancellations", summary)
	}
}

func TestModelUsesRunIDForArchivedHistoryProjection(t *testing.T) {
	targets := []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}
	run := &fakeActiveRun{}
	model := NewModel(Options{
		Command:  "echo ok",
		Workers:  2,
		SaveLogs: true,
		LogRoot:  t.TempDir(),
		Targets:  targets,
		startRun: fakeStart(run, nil),
	})

	updated, _ := updateSpecialKey(model, tea.KeyEnter)
	model = updated
	event := completedEvent("20260830T010203.000000000Z", "echo ok",
		runpkg.TargetSnapshot{Target: targets[0], Status: core.StatusSucceeded},
		runpkg.TargetSnapshot{Target: targets[1], Status: core.StatusSucceeded},
	)
	event.Run.LogID = event.Run.ID
	updatedModel, _ := model.Update(runEventMsg{event: event})
	model = updatedModel.(Model)
	if len(model.RunHistory) != 1 || model.RunHistory[0].LogID != "20260830T010203.000000000Z" {
		t.Fatalf("run history = %#v", model.RunHistory)
	}
}

func TestModelBackspaceRemovesRune(t *testing.T) {
	inputs := []struct {
		name  string
		value string
		want  string
	}{
		{name: "accented", value: "café", want: "caf"},
		{name: "emoji", value: "go 🚀", want: "go "},
	}
	fields := []struct {
		name    string
		prepare func(*Model, string)
		value   func(Model) string
	}{
		{
			name: "command",
			prepare: func(model *Model, value string) {
				model.Focus = FocusCommand
				model.Command = value
			},
			value: func(model Model) string { return model.Command },
		},
		{
			name: "filter",
			prepare: func(model *Model, value string) {
				model.Focus = FocusFilter
				model.Filter = value
			},
			value: func(model Model) string { return model.Filter },
		},
		{
			name: "palette",
			prepare: func(model *Model, value string) {
				model.ShowPalette = true
				model.Palette = value
			},
			value: func(model Model) string { return model.Palette },
		},
		{
			name: "history",
			prepare: func(model *Model, value string) {
				model.ShowHistory = true
				model.HistorySearching = true
				model.HistoryFilter = value
			},
			value: func(model Model) string { return model.HistoryFilter },
		},
	}

	for _, field := range fields {
		for _, input := range inputs {
			t.Run(field.name+"/"+input.name, func(t *testing.T) {
				model := NewModel(Options{})
				field.prepare(&model, input.value)

				model, _ = updateSpecialKey(model, tea.KeyBackspace)
				got := field.value(model)

				if !utf8.ValidString(got) {
					t.Fatalf("backspace produced invalid UTF-8: %q", got)
				}
				if got != input.want {
					t.Fatalf("backspace result = %q, want %q", got, input.want)
				}
			})
		}
	}
}

func TestCompletionNoticeOnlyMentionsRerunWhenFailed(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model.Status["api"] = core.StatusSucceeded
	model.Status["web"] = core.StatusSucceeded
	if notice := model.completionNotice(); notice != "run complete: 2 ok, 0 failed, 0 cancelled" {
		t.Fatalf("notice = %q", notice)
	}

	model.Status["web"] = core.StatusFailed
	if notice := model.completionNotice(); !strings.Contains(notice, "press R to rerun failed") {
		t.Fatalf("failed notice should mention rerun shortcut: %q", notice)
	}
}

func TestModelRunErrorsGuideNextAction(t *testing.T) {
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.Focus = FocusTargets
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.RunError != "command is empty; press : to edit" {
		t.Fatalf("run error = %q", model.RunError)
	}
	if model.Focus != FocusCommand || !model.ShowCommand {
		t.Fatalf("focus/overlay = %v/%t, want command overlay after empty run", model.Focus, model.ShowCommand)
	}
	// The suggestion list covers the counters row: the editor shows the error.
	if rendered := commandBarView(model, 100); !strings.Contains(stripANSI(rendered), "command is empty") || model.commandCursor != 0 || strings.Contains(stripANSI(rendered), "<type command") {
		t.Fatalf("empty run should open initialized command overlay:\n%s", stripANSI(rendered))
	}

	model = NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: false}}})
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.RunError != "no selected targets; press a to select/unselect all" {
		t.Fatalf("run error = %q", model.RunError)
	}

	model = NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: false}}})
	model.Filter = "api"
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.RunError != "no selected targets; press a to select/unselect matches" {
		t.Fatalf("run error = %q", model.RunError)
	}

	model = NewModel(Options{Command: "echo ok"})
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.RunError != "no target directories found" {
		t.Fatalf("run error = %q", model.RunError)
	}
}

func TestStatusRailRendersErrorsAndNotices(t *testing.T) {
	model := NewModel(Options{Command: "test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model, _ = updateWindowSize(model, 80, 24)
	model.RunError = "command is empty; press : to edit"
	view := model.View().Content
	plain := stripANSI(view)
	if !strings.Contains(plain, "✗ command is empty; press : to edit") {
		t.Fatalf("error status missing:\n%s", plain)
	}
	if !strings.Contains(view, "\x1b[") {
		t.Fatal("error bar should be styled")
	}
	if got := maxLineWidth(view); got > 80 {
		t.Fatalf("error view width = %d:\n%s", got, plain)
	}

	model.RunError = ""
	for _, notice := range []string{
		"workers set to 2",
		"selected 2 target(s)",
		"started 2 target(s)",
		"run complete: 0 ok, 0 failed, 1 cancelled",
	} {
		model.Notice = notice
		view = model.View().Content
		plain = stripANSI(view)
		if !strings.Contains(plain, "• "+notice) || strings.Contains(plain, "INFO ") || strings.Contains(plain, "WARN ") {
			t.Fatalf("action notice %q should show in the status rail:\n%s", notice, plain)
		}
		if got := maxLineWidth(view); got > 80 {
			t.Fatalf("notice view width = %d:\n%s", got, plain)
		}
	}

	model.Notice = "ignored"
	model.RunError = "boom"
	if plain = stripANSI(model.View().Content); strings.Contains(plain, "ignored") || !strings.Contains(plain, "✗ boom") {
		t.Fatalf("an error should take the place of the notice:\n%s", plain)
	}
}

func TestModelCancelsOnlySelectedRunningTarget(t *testing.T) {
	model := NewModel(Options{Command: "sleep 10", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: false},
	}})
	run := &fakeActiveRun{cancelResults: [][]string{{"api"}}}
	model.Running = true
	model.activeRun = run
	model.Status["api"] = core.StatusRunning
	model.Status["web"] = core.StatusRunning

	model, _ = updateKey(model, "delete")
	if run.cancelCalls != 1 {
		t.Fatal("selected api target should be cancelled")
	}
	if model.Status["api"] != core.StatusCancelled || model.Status["web"] != core.StatusRunning {
		t.Fatalf("statuses = %#v", model.Status)
	}

	updated, _ := model.Update(runEventMsg{event: completedEvent("run-1", "sleep 10",
		runpkg.TargetSnapshot{Target: model.Targets[0], Status: core.StatusCancelled},
		runpkg.TargetSnapshot{Target: model.Targets[1], Status: core.StatusSucceeded},
	)})
	model = updated.(Model)
	if model.Running {
		t.Fatal("model should stop after remaining target completes")
	}
	if model.Status["web"] != core.StatusSucceeded {
		t.Fatalf("web status = %s", model.Status["web"])
	}
}

func TestModelPassesModeAndWorkerLimitToRun(t *testing.T) {
	run := &fakeActiveRun{}
	var spec runpkg.Spec
	model := NewModel(Options{Command: "echo ok", Mode: core.ModeSerial, Workers: 7, Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}, startRun: fakeStart(run, &spec)})

	_, _ = updateSpecialKey(model, tea.KeyEnter)
	if spec.Mode != core.ModeSerial || spec.Workers != 7 {
		t.Fatalf("run spec = %#v", spec)
	}
}

func TestModelCancelsSelectedQueuedTargets(t *testing.T) {
	run := &fakeActiveRun{cancelResults: [][]string{{"web", "worker"}}}
	model := NewModel(Options{Command: "echo ok", Workers: 1, Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
		{ID: "worker", RelPath: "worker", Selected: true},
	}, startRun: fakeStart(run, nil)})
	updated, _ := updateSpecialKey(model, tea.KeyEnter)
	model = updated
	model.Status["api"] = core.StatusRunning
	model.Targets[0].Selected = false

	model, _ = updateKey(model, "delete")
	if model.Status["web"] != core.StatusQueued || model.Status["worker"] != core.StatusQueued {
		t.Fatalf("multi-target cancellation should wait for confirmation: %#v", model.Status)
	}
	model, _ = updateKey(model, "y")
	if model.Status["api"] != core.StatusRunning {
		t.Fatalf("active unselected target should keep running: %#v", model.Status)
	}
	if model.Status["web"] != core.StatusCancelled || model.Status["worker"] != core.StatusCancelled {
		t.Fatalf("queued selected targets should be cancelled: %#v", model.Status)
	}
	updatedModel, next := model.Update(runEventMsg{event: completedEvent("run-1", "echo ok",
		runpkg.TargetSnapshot{Target: model.Targets[0], Status: core.StatusSucceeded},
		runpkg.TargetSnapshot{Target: model.Targets[1], Status: core.StatusCancelled},
		runpkg.TargetSnapshot{Target: model.Targets[2], Status: core.StatusCancelled},
	)})
	model = updatedModel.(Model)
	if next != nil {
		t.Fatal("no follow-up command expected after queue was cancelled")
	}
	if model.Running {
		t.Fatal("model should stop after active target completes")
	}
	if len(model.RunHistory) != 1 || model.RunHistory[0].Cancelled != 2 {
		t.Fatalf("run history = %#v", model.RunHistory)
	}
}

func TestCancelAllClearsQueuedWork(t *testing.T) {
	run := &fakeActiveRun{cancelResults: [][]string{{"api", "web", "worker"}}}
	model := NewModel(Options{Command: "echo ok", Workers: 1, Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
		{ID: "worker", RelPath: "worker", Selected: true},
	}, startRun: fakeStart(run, nil)})
	updated, _ := updateSpecialKey(model, tea.KeyEnter)
	model = updated

	model.cancelAll()
	if run.cancelCalls != 1 {
		t.Fatal("cancelAll should call root cancel function")
	}
	for _, id := range []string{"api", "web", "worker"} {
		if model.Status[id] != core.StatusCancelled {
			t.Fatalf("%s status = %s, want cancelled", id, model.Status[id])
		}
	}

	updatedModel, next := model.Update(runEventMsg{event: completedEvent("run-1", "echo ok",
		runpkg.TargetSnapshot{Target: model.Targets[0], Status: core.StatusCancelled},
		runpkg.TargetSnapshot{Target: model.Targets[1], Status: core.StatusCancelled},
		runpkg.TargetSnapshot{Target: model.Targets[2], Status: core.StatusCancelled},
	)})
	model = updatedModel.(Model)
	if next != nil {
		t.Fatal("cancelAll should not schedule queued work after active target completes")
	}
	if model.Running {
		t.Fatal("model should stop after active cancellation completes")
	}
	if len(model.RunHistory) != 1 || model.RunHistory[0].Cancelled != 3 {
		t.Fatalf("run history = %#v", model.RunHistory)
	}
}

func TestCtrlCConfirmsBeforeCancellingActiveWorkAndQuitting(t *testing.T) {
	run := &fakeActiveRun{cancelResults: [][]string{{"api", "web"}}}
	model := NewModel(Options{Command: "echo ok", Workers: 1, Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}, startRun: fakeStart(run, nil)})
	updated, _ := updateSpecialKey(model, tea.KeyEnter)
	model = updated

	updated, cmd := updateKey(model, "ctrl+c")
	model = updated

	if cmd != nil {
		t.Fatal("ctrl+c should wait for confirmation before quitting")
	}
	if !model.ConfirmQuit {
		t.Fatal("ctrl+c should show quit confirmation")
	}
	if !model.ConfirmQuitYes {
		t.Fatal("quit confirmation should default to Yes")
	}
	if run.cancelCalls != 0 {
		t.Fatal("ctrl+c should not cancel the root run context before confirmation")
	}
	if model.Status["api"] == core.StatusCancelled || model.Status["web"] == core.StatusCancelled {
		t.Fatalf("statuses = %#v, want active work unchanged before confirmation", model.Status)
	}

	updated, cmd = updateKey(model, "enter")
	model = updated
	if run.cancelCalls != 1 {
		t.Fatal("enter on Yes should cancel the root run context")
	}
	if model.Status["api"] != core.StatusCancelled || model.Status["web"] != core.StatusCancelled {
		t.Fatalf("statuses = %#v, want all active work cancelled", model.Status)
	}
	if cmd == nil {
		t.Fatal("ctrl+c should return tea.Quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("ctrl+c command = %T, want tea.QuitMsg", cmd())
	}
}

func TestModelHistoryAndRerunFailed(t *testing.T) {
	model := NewModel(Options{Command: "go test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model.Status["api"] = core.StatusSucceeded
	model.Status["web"] = core.StatusFailed
	model.History = []string{"go test", "pnpm test"}

	model, _ = updateKey(model, "H")
	if !model.ShowHistory {
		t.Fatal("history should open")
	}
	model, _ = updateKey(model, "]")
	model, _ = updateSpecialKey(model, tea.KeyDown)
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.Command != "pnpm test" {
		t.Fatalf("command = %q, want history command", model.Command)
	}

	model, _ = updateSpecialKey(model, tea.KeyEsc)
	model, _ = updateKey(model, "R")
	if !model.ConfirmRun {
		t.Fatal("R should open rerun confirmation")
	}
	confirmView := stripANSI(model.View().Content)
	for _, want := range []string{"Rerun failed", "1 failed target will run again.", "command   pnpm test", "targets   web", "y Rerun", "n Cancel"} {
		if !strings.Contains(confirmView, want) {
			t.Fatalf("rerun confirmation should contain %q:\n%s", want, confirmView)
		}
	}
	model, _ = updateKey(model, "n")
	if model.ConfirmRun {
		t.Fatal("n should close rerun confirmation")
	}
	if model.Notice != "confirmation cancelled" {
		t.Fatalf("notice = %q", model.Notice)
	}
	model, _ = updateKey(model, "R")
	run := &fakeActiveRun{}
	var spec runpkg.Spec
	model.startLifecycle = fakeStart(run, &spec)
	updated, cmd := updateKey(model, "y")
	model = updated
	if cmd == nil {
		t.Fatal("confirm should start rerun")
	}
	if len(spec.Targets) != 1 || spec.Targets[0].ID != "web" {
		t.Fatalf("rerun targets = %#v", spec.Targets)
	}
	updatedModel, _ := model.Update(runEventMsg{event: completedEvent("run-1", spec.Command,
		runpkg.TargetSnapshot{Target: spec.Targets[0], Status: core.StatusSucceeded, OutputTail: "fixed\n"},
	)})
	model = updatedModel.(Model)
	if model.Status["web"] != core.StatusSucceeded {
		t.Fatalf("web status = %s", model.Status["web"])
	}
}

func TestModelHistoryOverlayShowsProjectRuns(t *testing.T) {
	tmp := t.TempDir()
	runHistory := filepath.Join(tmp, "project-history.jsonl")
	if err := history.AppendRun(runHistory, history.RunEntry{Command: "go test", Total: 2, Succeeded: 1, Failed: 1}); err != nil {
		t.Fatal(err)
	}
	model := NewModel(Options{
		Command:        "echo ok",
		RunHistoryPath: runHistory,
		Targets:        []core.Target{{ID: "api", RelPath: "api", Selected: true}},
	})
	model, _ = updateKey(model, "H")
	view := stripANSI(model.View().Content)
	for _, want := range []string{"Runs 1", "WHEN", "go test"} {
		if !strings.Contains(view, want) {
			t.Fatalf("history overlay should contain %q:\n%s", want, view)
		}
	}
}

func TestHistoryOverlayCanReuseProjectRunCommand(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.History = []string{"go test ./..."}
	model.RunHistory = []history.RunEntry{{Command: "pnpm test", Total: 3, Succeeded: 2, Failed: 1}}

	model, _ = updateKey(model, "H")
	if model.HistoryPos != 0 {
		t.Fatalf("history pos = %d, want first project run", model.HistoryPos)
	}
	view := historyView(model, 120, 24)
	if !strings.Contains(stripANSI(view), "▌") || !strings.Contains(view, "\x1b[") {
		t.Fatalf("selected project run should be highlighted:\n%s", view)
	}
	model, _ = updateKey(model, "r")
	if model.Command != "pnpm test" {
		t.Fatalf("command = %q, want selected project run command", model.Command)
	}
	if model.Focus != FocusCommand {
		t.Fatalf("focus = %v, want command", model.Focus)
	}
}

func TestHistoryOverlayIgnoresQAndClosesOnEscape(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.History = []string{"go test ./..."}
	model, _ = updateKey(model, "H")
	model, _ = updateKey(model, "q")
	if !model.ShowHistory {
		t.Fatal("q should not close history overlay")
	}
	model, _ = updateSpecialKey(model, tea.KeyEsc)
	if model.ShowHistory {
		t.Fatal("escape should close history overlay")
	}
}

func TestHistoryOverlaySupportsFuzzySearch(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.History = []string{"go test ./...", "pnpm lint", "terraform plan"}
	model.RunHistory = []history.RunEntry{
		{Command: "pnpm test", Total: 3, Succeeded: 2, Failed: 1},
		{Command: "docker build", Total: 1, Succeeded: 1},
	}

	model, _ = updateKey(model, "H")
	model, _ = updateKey(model, "/")
	if !model.HistorySearching {
		t.Fatal("/ should enable history search")
	}
	model = typeText(model, "pt")
	view := historyView(model, 120, 24)
	plain := stripANSI(view)
	for _, want := range []string{"/ pt", "Commands 1/3", "Runs 1/2", "pnpm test"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("history search should contain %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "terraform plan") || strings.Contains(plain, "docker build") || strings.Contains(plain, "pnpm lint") {
		t.Fatalf("history search should hide non-matches:\n%s", plain)
	}
	if !strings.Contains(view, "\x1b[") {
		t.Fatalf("history search matches should be styled:\n%s", view)
	}

	model, _ = updateKey(model, "ctrl+u")
	if model.HistoryFilter != "" || model.HistoryPos != 0 {
		t.Fatalf("ctrl+u should clear history search, filter/pos = %q/%d", model.HistoryFilter, model.HistoryPos)
	}
	model.HistoryFilter = "'pt"
	if commands := model.filteredHistoryCommands(); len(commands) != 0 {
		t.Fatalf("exact history search should not fuzzy match commands: %#v", commands)
	}
	if runs := model.filteredHistoryRuns(); len(runs) != 0 {
		t.Fatalf("exact history search should not fuzzy match runs: %#v", runs)
	}
}

func TestHistoryEnterNoMatchKeepsOverlayOpen(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.History = []string{"go test ./..."}
	model.RunHistory = []history.RunEntry{{Command: "pnpm test", Total: 2, Succeeded: 2}}

	model, _ = updateKey(model, "H")
	model, _ = updateKey(model, "/")
	model = typeText(model, "zzzz")
	model, _ = updateSpecialKey(model, tea.KeyEnter)

	if !model.ShowHistory || !model.HistorySearching {
		t.Fatal("no-match enter should keep history search open")
	}
	if model.RunError != "no project run matches" {
		t.Fatalf("run error = %q", model.RunError)
	}
	view := stripANSI(model.View().Content)
	for _, want := range []string{"History", "Commands 0", "No project runs match.", "✗ no project run matches"} {
		if !strings.Contains(view, want) {
			t.Fatalf("history no-match view should contain %q:\n%s", want, view)
		}
	}

	model, _ = updateSpecialKey(model, tea.KeyBackspace)
	if model.RunError != "" {
		t.Fatalf("editing history search should clear no-match error, got %q", model.RunError)
	}
}

func TestHistoryTabsAreScannableAndHighlightSelection(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.History = []string{"go test ./...", "pnpm test"}
	model.HistoryCommandPos = 1
	model.RunHistory = []history.RunEntry{
		{Command: "go test ./...", Total: 3, Succeeded: 2, Failed: 1},
		{Command: "pnpm test", Total: 2, Succeeded: 2},
		{Command: "sleep 10", Total: 1, Cancelled: 1},
	}
	model.ShowHistory = true
	runs := historyView(model, 120, 24)
	plain := stripANSI(runs)
	for _, want := range []string{"Commands 2", "Runs 3", "RESULT", "failed", "ok", "cancelled"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("run tab should contain %q:\n%s", want, plain)
		}
	}
	model.HistoryTab = historyTabCommands
	commands := historyView(model, 120, 24)
	for _, want := range []string{"COMMAND", "▌ 2", "pnpm test"} {
		if !strings.Contains(stripANSI(commands), want) {
			t.Fatalf("command tab should contain %q:\n%s", want, stripANSI(commands))
		}
	}
	if !strings.Contains(runs, "\x1b[") || !strings.Contains(commands, "\x1b[") {
		t.Fatal("selected rows and outcomes should be styled")
	}
}

func TestHistoryUsesProjectRunsTabAndRestoresTabCursors(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.History = []string{"go test ./...", "pnpm test"}
	model.RunHistory = []history.RunEntry{
		{Command: "go test ./...", Total: 1, Succeeded: 1},
		{Command: "pnpm test", Total: 1, Failed: 1},
	}

	model, _ = updateKey(model, "H")
	if model.HistoryTab != historyTabRuns || model.HistoryDepth != historyDepthRuns {
		t.Fatalf("history state = tab %v depth %v", model.HistoryTab, model.HistoryDepth)
	}
	model, _ = updateSpecialKey(model, tea.KeyDown)
	if model.HistoryPos != 1 {
		t.Fatalf("run cursor = %d, want 1", model.HistoryPos)
	}
	model, _ = updateKey(model, "]")
	if model.HistoryTab != historyTabCommands || model.HistoryCommandPos != 0 {
		t.Fatalf("commands state = tab %v cursor %d", model.HistoryTab, model.HistoryCommandPos)
	}
	model, _ = updateSpecialKey(model, tea.KeyDown)
	model, _ = updateKey(model, "[")
	if model.HistoryTab != historyTabRuns || model.HistoryPos != 1 || model.HistoryCommandPos != 1 {
		t.Fatalf("restored state = tab %v run %d command %d", model.HistoryTab, model.HistoryPos, model.HistoryCommandPos)
	}
}

func TestHistoryRunDiagnosticDefaultsToFailedAndCancelledTargets(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.RunHistory = []history.RunEntry{{
		Command: "go test ./...",
		Total:   3,
		Targets: []history.TargetEntry{
			{ID: "api", RelPath: "api", Status: core.StatusSucceeded},
			{ID: "web", RelPath: "services/web", Status: core.StatusFailed, Error: "exit status 1"},
			{ID: "docs", RelPath: "docs", Status: core.StatusCancelled},
		},
	}}

	model, _ = updateKey(model, "H")
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if model.HistoryDepth != historyDepthTargets {
		t.Fatalf("history depth = %v, want targets", model.HistoryDepth)
	}
	visible := model.visibleHistoryTargets()
	if len(visible) != 2 || visible[0].ID != "web" || visible[1].ID != "docs" {
		t.Fatalf("visible targets = %#v", visible)
	}
	model, _ = updateKey(model, "a")
	if visible := model.visibleHistoryTargets(); len(visible) != 3 {
		t.Fatalf("all targets = %#v", visible)
	}
	model, _ = updateSpecialKey(model, tea.KeyEsc)
	if model.HistoryDepth != historyDepthRuns || !model.ShowHistory {
		t.Fatalf("back state = depth %v show %v", model.HistoryDepth, model.ShowHistory)
	}
}

func TestHistoryResponsiveMasterDetailAndDrillDown(t *testing.T) {
	base := NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	base.RunHistory = []history.RunEntry{{
		Command: "go test ./...",
		Total:   2,
		Failed:  1,
		Targets: []history.TargetEntry{{ID: "web", RelPath: "services/web", Status: core.StatusFailed, Error: "exit status 1"}},
	}}
	base.ShowHistory = true

	wide, _ := updateWindowSize(base, 140, 40)
	wideView := stripANSI(wide.View().Content)
	if got := strings.Count(wide.View().Content, "\n") + 1; got != 40 {
		t.Fatalf("wide history height = %d, want 40:\n%s", got, wideView)
	}
	for _, want := range []string{"Runs 1", "Commands 0", "TARGETS", "DIAGNOSTIC", "services/web"} {
		if !strings.Contains(wideView, want) {
			t.Fatalf("wide history missing %q:\n%s", want, wideView)
		}
	}

	standard, _ := updateWindowSize(base, 99, 30)
	standardView := stripANSI(standard.View().Content)
	if strings.Contains(standardView, "services/web") {
		t.Fatalf("standard list should hide target detail before drill-down:\n%s", standardView)
	}
	standard, _ = updateSpecialKey(standard, tea.KeyEnter)
	if view := stripANSI(standard.View().Content); !strings.Contains(view, "Failed and cancelled targets") || !strings.Contains(view, "services/web") {
		t.Fatalf("standard diagnostic missing target detail:\n%s", view)
	}

	minimum, _ := updateWindowSize(base, 80, 20)
	minimumView := stripANSI(minimum.View().Content)
	if got := maxLineWidth(minimumView); got > 80 {
		t.Fatalf("minimum history width = %d:\n%s", got, minimumView)
	}
	if got := strings.Count(minimumView, "\n") + 1; got > 20 {
		t.Fatalf("minimum history height = %d:\n%s", got, minimumView)
	}
	minimum, _ = updateSpecialKey(minimum, tea.KeyEnter)
	minimumDiagnostic := stripANSI(minimum.View().Content)
	for _, want := range []string{"Failed and cancelled targets", "services/web", "exit status 1"} {
		if !strings.Contains(minimumDiagnostic, want) {
			t.Fatalf("minimum diagnostic missing %q:\n%s", want, minimumDiagnostic)
		}
	}
	minimum, _ = updateSpecialKey(minimum, tea.KeyPgUp)
	minimumMetadata := stripANSI(minimum.View().Content)
	for _, want := range []string{"command  go test ./...", "1 failed", "logs     unavailable"} {
		if !strings.Contains(minimumMetadata, want) {
			t.Fatalf("minimum metadata page missing %q:\n%s", want, minimumMetadata)
		}
	}
}

func TestHistoryDiagnosticOverlayGolden(t *testing.T) {
	started := time.Date(2026, time.August, 15, 12, 0, 0, 0, time.Local)
	ended := started.Add(1250 * time.Millisecond)
	model := NewModel(Options{Command: "echo current", Targets: []core.Target{{ID: "web", RelPath: "services/web", Selected: true}}})
	model.ShowHistory = true
	model.History = []string{"go test ./...", "pnpm test"}
	model.RunHistory = []history.RunEntry{{
		Started:   started,
		Ended:     ended,
		Command:   "pnpm test --filter web",
		LogID:     "run-1",
		Total:     2,
		Succeeded: 1,
		Failed:    1,
		Targets: []history.TargetEntry{
			{ID: "api", RelPath: "services/api", Status: core.StatusSucceeded, ExitCode: 0, Started: started, Ended: ended},
			{ID: "web", RelPath: "services/web", Status: core.StatusFailed, ExitCode: 1, Error: "exit status 1", Started: started, Ended: ended},
		},
	}}

	wide := normalizeHistoryGolden(historyView(model, 120, 16))
	model.HistoryDepth = historyDepthTargets
	compact := normalizeHistoryGolden(historyView(model, 80, 11))
	got := "wide:\n" + wide + "\n\ncompact:\n" + compact
	want, err := readGolden("testdata/TestHistoryDiagnosticOverlayGolden.golden", got)
	if err != nil {
		t.Fatal(err)
	}
	wantText := strings.TrimSpace(string(want))
	gotText := strings.TrimSpace(got)
	if gotText != wantText {
		index := 0
		for index < len(gotText) && index < len(wantText) && gotText[index] == wantText[index] {
			index++
		}
		start := max(0, index-24)
		endGot := min(len(gotText), index+48)
		endWant := min(len(wantText), index+48)
		t.Fatalf("golden mismatch at byte %d (got %d bytes, want %d): got %q want %q\n--- got ---\n%s\n--- want ---\n%s", index, len(gotText), len(wantText), gotText[start:endGot], wantText[start:endWant], got, want)
	}
}

func TestHistoryOverlayKeepsDefaultBackgroundOutsideHighlights(t *testing.T) {
	model := NewModel(Options{})
	cells := []string{"12:00", model.renderStatus(core.StatusSucceeded, "ok"), "1/1", "echo ok"}
	rendered := model.th.TableRow(historyRunColumns, cells, 72, theme.StateNormal)
	if containsANSIBackground(rendered) {
		t.Fatalf("ordinary history row paints a background: %q", rendered)
	}
}

func TestHistoryDiagnosticWithoutColor(t *testing.T) {
	if os.Getenv("RUNNY_NO_COLOR_TEST") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHistoryDiagnosticWithoutColor$")
		cmd.Env = append(os.Environ(), "RUNNY_NO_COLOR_TEST=1", "NO_COLOR=1")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("no-color subprocess: %v\n%s", err, output)
		}
		return
	}

	model := NewModel(Options{Theme: monochromeTheme(), Command: "echo ok", Targets: []core.Target{{ID: "web", RelPath: "web", Selected: true}}})
	model.ShowHistory = true
	model.RunHistory = []history.RunEntry{{
		Command: "pnpm test", Total: 1, Failed: 1,
		Targets: []history.TargetEntry{{ID: "web", RelPath: "web", Status: core.StatusFailed, ExitCode: 1}},
	}}
	rendered := historyView(model, 120, 16)
	if strings.Contains(rendered, "[38;") || strings.Contains(rendered, ";38;") || containsANSIBackground(rendered) {
		t.Fatalf("no-color history contains color SGR: %q", rendered)
	}
	for _, want := range []string{"›", "1 failed", "web"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("no-color history missing %q:\n%s", want, rendered)
		}
	}
}

func normalizeHistoryGolden(rendered string) string {
	lines := []string{}
	for _, line := range strings.Split(stripANSI(rendered), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "╭") || strings.HasPrefix(line, "╰") {
			continue
		}
		line = strings.Trim(line, "│ ")
		if line == "" {
			continue
		}
		lines = append(lines, strings.Join(strings.Fields(line), " "))
	}
	return strings.Join(lines, "\n")
}

func TestHistoryRerunFailedConfirmsHistoricalCommandAndTargets(t *testing.T) {
	model := NewModel(Options{Command: "echo current", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "services/web", Selected: true},
	}})
	model.RunHistory = []history.RunEntry{{
		Command: "pnpm test",
		Total:   2,
		Failed:  1,
		Targets: []history.TargetEntry{
			{ID: "api", RelPath: "api", Status: core.StatusSucceeded},
			{ID: "web", RelPath: "services/web", Status: core.StatusFailed},
		},
	}}

	model, _ = updateKey(model, "H")
	model, _ = updateKey(model, "R")
	if model.ShowHistory || !model.ConfirmRun {
		t.Fatalf("history/confirm = %v/%v", model.ShowHistory, model.ConfirmRun)
	}
	if model.Command != "echo current" {
		t.Fatalf("command changed before confirmation = %q", model.Command)
	}
	confirm := stripANSI(model.View().Content)
	for _, want := range []string{"Rerun failed", "1 failed target will run again.", "command   pnpm test", "targets   services/web"} {
		if !strings.Contains(confirm, want) {
			t.Fatalf("historical confirmation missing %q:\n%s", want, confirm)
		}
	}

	run := &fakeActiveRun{}
	var request runpkg.Spec
	model.startLifecycle = fakeStart(run, &request)
	model, cmd := updateKey(model, "y")
	if cmd == nil {
		t.Fatal("historical confirmation should start run")
	}
	if model.Command != "pnpm test" {
		t.Fatalf("confirmed command = %q", model.Command)
	}
	if request.Command != "pnpm test" || len(request.Targets) != 1 || request.Targets[0].ID != "web" {
		t.Fatalf("historical request = %#v", request)
	}
}

func TestHistoryLoadsPersistedTargetLogAsynchronously(t *testing.T) {
	root := t.TempDir()
	runID := "20260815T080000.000000000Z"
	logPath := filepath.Join(root, runID, "services", "web.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte("line one\nline two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	model := NewModel(Options{Command: "echo ok", LogRoot: root, Targets: []core.Target{{ID: "web", RelPath: "services/web", Selected: true}}})
	model.RunHistory = []history.RunEntry{{
		Command: "pnpm test",
		Total:   1,
		Failed:  1,
		LogID:   runID,
		Targets: []history.TargetEntry{{ID: "services/web", RelPath: "services/web", Status: core.StatusFailed}},
	}}

	model, _ = updateKey(model, "H")
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	model, cmd := updateSpecialKey(model, tea.KeyEnter)
	if model.HistoryDepth != historyDepthLogs || !model.HistoryLogLoading || cmd == nil {
		t.Fatalf("log loading state = depth %v loading %v cmd %v", model.HistoryDepth, model.HistoryLogLoading, cmd != nil)
	}
	updated, _ := model.Update(commandMsg[historyLogLoadedMsg](cmd))
	model = updated.(Model)
	if model.HistoryLogLoading || model.HistoryLogError != "" || model.HistoryLog != "line one\nline two\n" {
		t.Fatalf("loaded log = loading %v error %q content %q", model.HistoryLogLoading, model.HistoryLogError, model.HistoryLog)
	}
	if view := stripANSI(historyView(model, 100, 20)); !strings.Contains(view, "LOGS  services/web") || !strings.Contains(view, "line two") {
		t.Fatalf("log viewport missing content:\n%s", view)
	}
	model, _ = updateKey(model, "a")
	if model.HistoryShowAll || model.HistoryDepth != historyDepthLogs || model.HistoryLog != "line one\nline two\n" {
		t.Fatalf("a should not mutate log selection: showAll=%v depth=%v content=%q", model.HistoryShowAll, model.HistoryDepth, model.HistoryLog)
	}
}

func TestHistoryLogWrapsTerraformPlanLinesWithoutTruncation(t *testing.T) {
	planLine := "module.network.aws_security_group_rule.allow_https_from_private_networks[\"10.0.0.0/8\"]"
	model := NewModel(Options{Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
	model.RunHistory = []history.RunEntry{{
		Command: "terraform plan",
		Total:   1,
		Failed:  1,
		Targets: []history.TargetEntry{{ID: "api", RelPath: "api", Status: core.StatusFailed}},
	}}
	model.ShowHistory = true
	model.HistoryDepth = historyDepthLogs
	model.HistoryLog = planLine
	model, _ = updateWindowSize(model, 60, 20)

	view := stripANSI(model.View().Content)
	for _, want := range []string{"module.network.aws_security", "[\"10.0.0.0/8\"]"} {
		if !strings.Contains(view, want) {
			t.Fatalf("history log missing %q:\n%s", want, view)
		}
	}
	if got := maxLineWidth(view); got > 60 {
		t.Fatalf("history log width = %d, want at most 60", got)
	}
}

func TestHistoryLogWithoutPersistenceExplainsUnavailableOutput(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "web", RelPath: "web", Selected: true}}})
	model.RunHistory = []history.RunEntry{{
		Command: "pnpm test",
		Total:   1,
		Failed:  1,
		Targets: []history.TargetEntry{{ID: "web", RelPath: "web", Status: core.StatusFailed}},
	}}

	model, _ = updateKey(model, "H")
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	model, cmd := updateSpecialKey(model, tea.KeyEnter)
	if cmd != nil || model.HistoryDepth != historyDepthLogs || model.HistoryLogError == "" {
		t.Fatalf("unavailable state = depth %v error %q cmd %v", model.HistoryDepth, model.HistoryLogError, cmd != nil)
	}
	if view := stripANSI(historyView(model, 100, 20)); !strings.Contains(view, "--save-logs") {
		t.Fatalf("unavailable viewport should explain persistence:\n%s", view)
	}
}

func TestHistoryLogEmptyReadErrorAndBackStack(t *testing.T) {
	root := t.TempDir()
	runID := "run"
	logPath := filepath.Join(root, runID, "web.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	model := NewModel(Options{Command: "echo ok", LogRoot: root, Targets: []core.Target{{ID: "web", RelPath: "web", Selected: true}}})
	model.RunHistory = []history.RunEntry{{
		Command: "pnpm test", Total: 1, Failed: 1, LogID: runID,
		Targets: []history.TargetEntry{{ID: "web", RelPath: "web", Status: core.StatusFailed}},
	}}
	model, _ = updateKey(model, "H")
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	model, cmd := updateSpecialKey(model, tea.KeyEnter)
	updated, _ := model.Update(commandMsg[historyLogLoadedMsg](cmd))
	model = updated.(Model)
	if view := stripANSI(historyView(model, 100, 20)); !strings.Contains(view, "(empty log)") {
		t.Fatalf("empty log state missing:\n%s", view)
	}

	if err := os.Remove(logPath); err != nil {
		t.Fatal(err)
	}
	model.HistoryDepth = historyDepthTargets
	model, cmd = updateSpecialKey(model, tea.KeyEnter)
	updated, _ = model.Update(commandMsg[historyLogLoadedMsg](cmd))
	model = updated.(Model)
	if model.HistoryLogError == "" || !strings.Contains(model.HistoryLogError, "logs unavailable") {
		t.Fatalf("read error = %q", model.HistoryLogError)
	}

	model, _ = updateSpecialKey(model, tea.KeyEsc)
	if model.HistoryDepth != historyDepthTargets || !model.ShowHistory {
		t.Fatalf("log back state = %v/%v", model.HistoryDepth, model.ShowHistory)
	}
	model, _ = updateSpecialKey(model, tea.KeyEsc)
	if model.HistoryDepth != historyDepthRuns || !model.ShowHistory {
		t.Fatalf("target back state = %v/%v", model.HistoryDepth, model.ShowHistory)
	}
	model, _ = updateSpecialKey(model, tea.KeyEsc)
	if model.ShowHistory {
		t.Fatal("run back should close history")
	}
}

func TestHistoryLegacyRunExplainsMissingTargetDetails(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "web", RelPath: "web", Selected: true}}})
	model.RunHistory = []history.RunEntry{{Command: "legacy command", Total: 1, Failed: 1}}
	model, _ = updateWindowSize(model, 100, 30)
	model, _ = updateKey(model, "H")
	model, _ = updateSpecialKey(model, tea.KeyEnter)
	if view := stripANSI(model.View().Content); !strings.Contains(view, "target details unavailable for legacy run") {
		t.Fatalf("legacy explanation missing:\n%s", view)
	}
}

func TestHistoryLogOffsetClampsAtEndAndAfterResize(t *testing.T) {
	model := NewModel(Options{Command: "echo ok", Targets: []core.Target{{ID: "web", RelPath: "web", Selected: true}}})
	model.ShowHistory = true
	model.HistoryDepth = historyDepthLogs
	model.HistoryLog = strings.Repeat("line\n", 20)
	model, _ = updateWindowSize(model, 80, 20)
	for range 100 {
		model.moveHistorySelection(1)
	}
	if model.historyLogViewport.YOffset() != model.maxHistoryLogOffset() {
		t.Fatalf("log offset = %d, max = %d", model.historyLogViewport.YOffset(), model.maxHistoryLogOffset())
	}
	before := model.historyLogViewport.YOffset()
	model.moveHistorySelection(-1)
	if model.historyLogViewport.YOffset() != before-1 {
		t.Fatalf("up from end offset = %d, want %d", model.historyLogViewport.YOffset(), before-1)
	}
	model, _ = updateWindowSize(model, 140, 40)
	if model.historyLogViewport.YOffset() != 0 {
		t.Fatalf("resized log offset = %d, want 0", model.historyLogViewport.YOffset())
	}
}

func updateKey(model Model, key string) (Model, tea.Cmd) {
	msg := tea.KeyPressMsg(tea.Key{Text: key})
	if key == "delete" {
		msg = tea.KeyPressMsg(tea.Key{Code: tea.KeyDelete})
	}
	updated, cmd := model.Update(msg)
	return updated.(Model), cmd
}

func updateNamedKey(model Model, key string) (Model, tea.Cmd) {
	updated, cmd := model.Update(tea.KeyPressMsg(tea.Key{Text: key}))
	return updated.(Model), cmd
}

func typeText(model Model, text string) Model {
	for _, char := range text {
		model, _ = updateKey(model, string(char))
	}
	return model
}

func runPaletteCommand(model Model, command string) (Model, tea.Cmd) {
	model, _ = updateCtrlKey(model, 'p')
	model = typeText(model, command)
	return updateSpecialKey(model, tea.KeyEnter)
}

func updateCtrlKey(model Model, key rune) (Model, tea.Cmd) {
	updated, cmd := model.Update(tea.KeyPressMsg(tea.Key{Code: key, Mod: tea.ModCtrl}))
	return updated.(Model), cmd
}

func updateSpecialKey(model Model, key rune) (Model, tea.Cmd) {
	updated, cmd := model.Update(tea.KeyPressMsg(tea.Key{Code: key}))
	return updated.(Model), cmd
}

func updateWindowSize(model Model, width int, height int) (Model, tea.Cmd) {
	updated, cmd := model.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return updated.(Model), cmd
}

func applyCmd(t *testing.T, model Model, cmd tea.Cmd) Model {
	t.Helper()
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, child := range batch {
			model = applyCmd(t, model, child)
		}
		return model
	}
	updated, _ := model.Update(msg)
	return updated.(Model)
}

func applyOneCmd(t *testing.T, model Model, cmd tea.Cmd) (Model, tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return model, nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var next tea.Cmd
		for _, child := range batch {
			model, next = applyOneCmd(t, model, child)
		}
		return model, next
	}
	updated, next := model.Update(msg)
	return updated.(Model), next
}

func TestCountersKeepPillsWhenTheNoticeWouldBeCut(t *testing.T) {
	model := NewModel(Options{Command: "go test", Targets: []core.Target{
		{ID: "api", RelPath: "api", Selected: true},
		{ID: "web", RelPath: "web", Selected: true},
	}})
	model.Status["api"] = core.StatusSucceeded
	model.Status["web"] = core.StatusFailed
	model.Notice = "run complete: 1 ok, 1 failed, 0 cancelled · press R to rerun failed"

	narrow := stripANSI(model.renderCounters(60))
	if strings.Contains(narrow, "…") || !strings.Contains(narrow, "✓ 1") || !strings.Contains(narrow, "✗ 1") {
		t.Fatalf("a notice wider than the row should give way to the counters:\n%s", narrow)
	}
	model.Notice = "selected 2 target(s)"
	if short := stripANSI(model.renderCounters(60)); !strings.Contains(short, "selected 2 target(s)") {
		t.Fatalf("a notice that fits should stay visible:\n%s", short)
	}
}

func TestHelpRowsFitTheModalAtEveryWidth(t *testing.T) {
	for _, width := range []int{60, 70, 79, 80, 95, 96, 120} {
		model := NewModel(Options{Command: "go test", Targets: []core.Target{{ID: "api", RelPath: "api", Selected: true}}})
		model, _ = updateWindowSize(model, width, 40)
		model, _ = updateKey(model, "?")
		for _, line := range strings.Split(stripANSI(model.View().Content), "\n") {
			// A cut binding ends with the ellipsis; the overflow notice starts with it.
			if trimmed := strings.TrimSpace(line); strings.HasSuffix(trimmed, "…") && strings.Contains(trimmed, "next/prev") {
				t.Fatalf("%d columns: keymap row is cut: %q", width, line)
			}
		}
		if view := stripANSI(model.View().Content); !strings.Contains(view, "n/N next/prev match") {
			t.Fatalf("%d columns: keymap should show whole bindings:\n%s", width, view)
		}
	}
}
