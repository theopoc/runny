package tui

import (
	"image/color"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/theopoc/runny/internal/tui/theme"
)

func TestModelDefaultsToDeterministicTheme(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	model := NewModel(Options{})
	if model.th.Mode != theme.Dark || model.th.Profile != colorprofile.TrueColor || !model.th.Unicode {
		t.Fatalf("default theme = %s %s unicode=%v, want dark truecolor unicode regardless of the environment", model.th.Mode, model.th.Profile, model.th.Unicode)
	}
	if model.Init() != nil {
		t.Fatal("a model with a fixed theme should not query the terminal background")
	}
}

func TestBackgroundColorSwitchesPaletteOnlyWhenDetecting(t *testing.T) {
	white := tea.BackgroundColorMsg{Color: color.White}
	black := tea.BackgroundColorMsg{Color: color.Black}

	auto := NewModel(Options{DetectBackground: true})
	if auto.Init() == nil {
		t.Fatal("auto theme should query the terminal background on startup")
	}
	next, _ := auto.Update(white)
	auto = next.(Model)
	if auto.th.Mode != theme.Light {
		t.Fatalf("light background should select the light palette, got %s", auto.th.Mode)
	}
	next, _ = auto.Update(black)
	if got := next.(Model).th.Mode; got != theme.Dark {
		t.Fatalf("dark background should select the dark palette, got %s", got)
	}

	forced := NewModel(Options{Theme: theme.New(theme.Options{Mode: theme.Dark, Profile: colorprofile.TrueColor})})
	next, _ = forced.Update(white)
	if got := next.(Model).th.Mode; got != theme.Dark {
		t.Fatalf("a forced theme must ignore the terminal background, got %s", got)
	}
}

func TestColorProfileMessageRethemesButNeverLeavesMonochrome(t *testing.T) {
	model := NewModel(Options{Theme: theme.New(theme.Options{Mode: theme.Light, Profile: colorprofile.TrueColor, ASCII: true})})
	next, _ := model.Update(tea.ColorProfileMsg{Profile: colorprofile.ANSI256})
	model = next.(Model)
	if model.th.Profile != colorprofile.ANSI256 || model.th.Mode != theme.Light || model.th.Unicode {
		t.Fatalf("profile change should keep mode and glyph set: %s %s unicode=%v", model.th.Mode, model.th.Profile, model.th.Unicode)
	}

	mono := NewModel(Options{Theme: theme.New(theme.Options{Profile: colorprofile.ASCII})})
	next, _ = mono.Update(tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	if got := next.(Model).th.Profile; got != colorprofile.ASCII {
		t.Fatalf("NO_COLOR theme must stay monochrome after a capability upgrade, got %s", got)
	}
}
