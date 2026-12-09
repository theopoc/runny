package theme

import (
	"flag"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

var update = flag.Bool("update", false, "rewrite golden files")

var sgrPattern = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// sgrUse reports which kinds of SGR attributes a rendered string contains.
type sgrUse struct {
	truecolor, indexed, basic, background, reverse, any bool
}

func scanSGR(value string) sgrUse {
	var use sgrUse
	for _, match := range sgrPattern.FindAllStringSubmatch(value, -1) {
		use.any = true
		params := strings.Split(match[1], ";")
		for i := 0; i < len(params); i++ {
			n, _ := strconv.Atoi(params[i])
			switch {
			case n == 38 || n == 48:
				if n == 48 {
					use.background = true
				}
				if i+1 < len(params) && params[i+1] == "2" {
					use.truecolor = true
					i += 4
				} else if i+1 < len(params) && params[i+1] == "5" {
					use.indexed = true
					i += 2
				}
			case n >= 30 && n <= 37, n >= 90 && n <= 97:
				use.basic = true
			case n >= 40 && n <= 47, n >= 100 && n <= 107:
				use.basic = true
				use.background = true
			case n == 7:
				use.reverse = true
			}
		}
	}
	return use
}

func allThemes() map[string]*Theme {
	themes := map[string]*Theme{}
	for _, mode := range []Mode{Dark, Light} {
		for _, profile := range []colorprofile.Profile{colorprofile.TrueColor, colorprofile.ANSI256, colorprofile.ANSI, colorprofile.ASCII} {
			themes[fmt.Sprintf("%s-%s", mode, profile)] = New(Options{Mode: mode, Profile: profile})
		}
	}
	themes["dark-ascii-glyphs"] = New(Options{Mode: Dark, Profile: colorprofile.ASCII, ASCII: true})
	return themes
}

func TestColorsDegradeWithProfile(t *testing.T) {
	for _, mode := range []Mode{Dark, Light} {
		rendered := func(profile colorprofile.Profile) string {
			return Showcase(New(Options{Mode: mode, Profile: profile}), 100)
		}
		if use := scanSGR(rendered(colorprofile.TrueColor)); !use.truecolor || use.indexed || use.basic {
			t.Fatalf("%s truecolor theme should emit only 24-bit colors: %+v", mode, use)
		}
		if use := scanSGR(rendered(colorprofile.ANSI256)); use.truecolor || !use.indexed || use.basic {
			t.Fatalf("%s 256-color theme should emit only indexed colors: %+v", mode, use)
		}
		if use := scanSGR(rendered(colorprofile.ANSI)); use.truecolor || use.indexed || !use.basic || use.background {
			t.Fatalf("%s 16-color theme should emit only basic foreground colors: %+v", mode, use)
		}
		use := scanSGR(rendered(colorprofile.ASCII))
		if use.truecolor || use.indexed || use.basic || use.background {
			t.Fatalf("%s monochrome theme should emit no color: %+v", mode, use)
		}
		if !use.any || !use.reverse {
			t.Fatalf("%s monochrome theme should keep bold, faint and reverse attributes: %+v", mode, use)
		}
		if plain := rendered(colorprofile.NoTTY); strings.Contains(plain, "\x1b") {
			t.Fatalf("%s theme must not emit escape sequences without a terminal", mode)
		}
	}
}

func TestSelectionsUseReverseVideoWithoutFills(t *testing.T) {
	for _, profile := range []colorprofile.Profile{colorprofile.ANSI, colorprofile.ASCII} {
		th := New(Options{Profile: profile})
		for name, style := range map[string]lipgloss.Style{"selection": th.Text.Selection, "danger": th.Text.Danger} {
			if !style.GetReverse() {
				t.Fatalf("%s %s should use reverse video", profile, name)
			}
			if _, inherited := style.GetBackground().(lipgloss.NoColor); !inherited {
				t.Fatalf("%s %s should not paint a background", profile, name)
			}
		}
	}
}

// Text styles never paint a background. Chrome paints surfaces when the
// terminal has 256 colors or more; below that only selection fills, the
// cursor cell and search matches may, and everything else inherits the
// terminal's background.
func TestOnlySurfacesAndSelectionsPaintBackground(t *testing.T) {
	for name, th := range allThemes() {
		text := th.Text
		plain := map[string]lipgloss.Style{
			"Body": text.Body, "Strong": text.Strong, "Muted": text.Muted, "Subtle": text.Subtle,
			"Disabled": text.Disabled, "Placeholder": text.Placeholder, "Title": text.Title,
			"TitleRest": text.TitleRest, "Accent": text.Accent, "Key": text.Key, "Success": text.Success,
			"Warning": text.Warning, "Error": text.Error, "Info": text.Info, "Border": text.Border,
			"BorderFocus": text.BorderFocus, "BorderError": text.BorderError, "TabActive": text.TabActive,
		}
		for styleName, style := range plain {
			if use := scanSGR(style.Render("x")); use.background || use.reverse {
				t.Fatalf("%s %s must not paint a background", name, styleName)
			}
		}
		chrome := strings.Join([]string{
			strings.Join(th.Panel(Panel{Title: "Tasks", Rows: []string{"row"}, Width: 30, State: StateFocus}), "\n"),
			th.Bar(th.ErrorMessage("failed"), th.Text.Muted.Render("follow:on"), 60),
			th.HelpBar([]Hint{{"q", "Quit"}}, 40),
			th.Tabs([]string{"a", "b"}, 0),
			strings.Join(th.EmptyState("empty", "hint"), "\n"),
			strings.Join(th.Toast(ToneSuccess, th.Sym.Success, "Copied", 30), "\n"),
			th.Header(Header{App: "runny", Tabs: []HeaderTab{{"1", "Run"}, {"2", "History"}}, Width: 60}),
			th.Capsules(th.Pill(ToneSuccess, "2 ok"), th.Chip("parallel"), th.Keycap("enter")),
			th.Segments([]Segment{{ToneSuccess, 2}, {ToneError, 1}}, 30),
			th.Meter(1, 2, true),
			th.InputRow("/", "web", 30, StateFocus),
			th.On(SurfaceWell, "output", 30),
			strings.Join(th.Modal(Modal{Title: "Confirm", Rows: []string{th.Button("y Yes", StateNormal, false)}, Width: 60}), "\n"),
		}, "\n")
		use := scanSGR(chrome)
		if use.reverse {
			t.Fatalf("%s chrome must not use reverse video:\n%q", name, chrome)
		}
		if use.background != th.Painted() {
			t.Fatalf("%s chrome background = %v, want %v (painted surfaces):\n%q", name, use.background, th.Painted(), chrome)
		}
	}
}

func TestContrastMeetsWCAGAA(t *testing.T) {
	backgrounds := map[Mode][]string{
		Dark:  {"#000000", "#1E1E2E", "#282C34"},
		Light: {"#FFFFFF", "#FAFAFA", "#EEEEEE"},
	}
	for _, mode := range []Mode{Dark, Light} {
		p := paletteFor(mode)
		text := map[string]token{
			"fg.muted": p.fgMuted, "fg.subtle": p.fgSubtle, "accent": p.accent, "success": p.success,
			"warning": p.warning, "error": p.danger, "info": p.info,
		}
		// Every text color is readable on the card and the well; faint text
		// is lifted on the lighter surfaces, so it is not checked there.
		surfaces := map[string]token{"surface": p.surface, "well": p.well, "raised": p.raised, "cursor": p.cursorRow}
		for surfaceName, surface := range surfaces {
			for name, tok := range text {
				lifted := surfaceName == "raised" || surfaceName == "cursor"
				if lifted && (name == "fg.subtle" || (name == "fg.muted" && surfaceName == "cursor")) {
					continue
				}
				minimum := 4.5
				if surfaceName == "cursor" && name == "accent" {
					// On the current row the accent only colors glyphs.
					minimum = 3
				}
				levels := map[string][2]string{
					"truecolor": {tok.truecolor, surface.truecolor},
					"256":       {xtermHex(t, tok.ansi256), xtermHex(t, surface.ansi256)},
				}
				for level, pair := range levels {
					if ratio := contrast(t, pair[0], pair[1]); ratio < minimum-0.05 {
						t.Errorf("%s %s (%s %s) on %s %s = %.2f:1, want >= %.1f:1", mode, name, level, pair[0], surfaceName, pair[1], ratio, minimum)
					}
				}
			}
			if ratio := contrast(t, p.onSurface.truecolor, surface.truecolor); surfaceName != "cursor" && ratio < 7 {
				t.Errorf("%s text on %s = %.2f:1, want >= 7:1", mode, surfaceName, ratio)
			}
		}
		if ratio := contrast(t, p.onCursorRow.truecolor, p.cursorRow.truecolor); ratio < 7 {
			t.Errorf("%s text on the current row = %.2f:1, want >= 7:1", mode, ratio)
		}
		if ratio := contrast(t, xtermHex(t, p.onCursorRow.ansi256), xtermHex(t, p.cursorRow.ansi256)); ratio < 7 {
			t.Errorf("%s text on the current row (256) = %.2f:1, want >= 7:1", mode, ratio)
		}
		// A pill shows its tone on a tint of the same tone.
		for name, tok := range map[string]token{"accent": p.accent, "success": p.success, "warning": p.warning, "error": p.danger, "info": p.info} {
			tinted := blend(tok.truecolor, p.surface.truecolor, p.tint)
			if ratio := contrast(t, tok.truecolor, tinted); ratio < 4.5 {
				t.Errorf("%s %s pill = %.2f:1 on %s, want >= 4.5:1", mode, name, ratio, tinted)
			}
		}
		if ratio := contrast(t, p.fgMuted.truecolor, blend(p.fgSubtle.truecolor, p.surface.truecolor, p.tint)); ratio < 4.5 {
			t.Errorf("%s neutral pill = %.2f:1, want >= 4.5:1", mode, ratio)
		}
		for name, tok := range text {
			for _, bg := range backgrounds[mode] {
				for level, value := range map[string]string{"truecolor": tok.truecolor, "256": xtermHex(t, tok.ansi256)} {
					minimum := 4.5
					if name == "fg.subtle" && level == "256" {
						// The xterm gray ramp has no step between 4.3:1 and 5.6:1 on tinted backgrounds.
						minimum = 4.0
					}
					if ratio := contrast(t, value, bg); ratio < minimum {
						t.Errorf("%s %s (%s %s) on %s = %.2f:1, want >= %.1f:1", mode, name, level, value, bg, ratio, minimum)
					}
				}
			}
		}
		for _, bg := range backgrounds[mode] {
			if ratio := contrast(t, p.border.truecolor, bg); ratio < 2.5 {
				t.Errorf("%s border on %s = %.2f:1, want >= 2.5:1", mode, bg, ratio)
			}
		}
		for name, fill := range map[string]token{"selection": p.selection, "error": p.danger, "warning": p.warning} {
			if ratio := contrast(t, p.onSelection.truecolor, fill.truecolor); ratio < 4.5 {
				t.Errorf("%s text on %s fill = %.2f:1, want >= 4.5:1", mode, name, ratio)
			}
			if ratio := contrast(t, xtermHex(t, p.onSelection.ansi256), xtermHex(t, fill.ansi256)); ratio < 4.5 {
				t.Errorf("%s text on %s fill (256) = %.2f:1, want >= 4.5:1", mode, name, ratio)
			}
		}
	}
}

func TestSymbolsHaveASCIIFallback(t *testing.T) {
	th := New(Options{ASCII: true})
	rendered := ansi.Strip(Showcase(th, 100))
	for i, r := range rendered {
		if r >= utf8.RuneSelf {
			t.Fatalf("ASCII theme rendered non-ASCII rune %q at byte %d", r, i)
		}
	}
	for name, frames := range map[string][]string{"unicode": unicodeSymbols.Spinner, "ascii": asciiSymbols.Spinner} {
		for _, frame := range frames {
			if Width(frame) != 1 {
				t.Fatalf("%s spinner frame %q must be one cell wide", name, frame)
			}
		}
	}
}

func TestTruncateUsesEllipsisAndPreservesWidth(t *testing.T) {
	th := Default()
	if got := th.Truncate("abcdefghij", 6); got != "abcde…" {
		t.Fatalf("Truncate = %q, want %q", got, "abcde…")
	}
	if got := th.Truncate("abc", 6); got != "abc" {
		t.Fatalf("Truncate should not touch short text, got %q", got)
	}
	if got := th.Truncate("abc", 0); got != "" {
		t.Fatalf("Truncate to zero width = %q, want empty", got)
	}
	styled := th.Text.Error.Render("abcdefghij")
	if got := th.Truncate(styled, 6); Width(got) != 6 || ansi.Strip(got) != "abcde…" {
		t.Fatalf("styled Truncate = %q (width %d)", ansi.Strip(got), Width(got))
	}
	ascii := New(Options{ASCII: true})
	if got := ascii.Truncate("abcdefghij", 6); got != "abc..." {
		t.Fatalf("ASCII Truncate = %q, want %q", got, "abc...")
	}
	if got := ascii.Truncate("abcdefghij", 2); Width(got) != 2 {
		t.Fatalf("ASCII Truncate narrower than the ellipsis = %q", got)
	}
	if got := th.Fit("ab", 5); got != "ab   " {
		t.Fatalf("Fit = %q", got)
	}
}

func TestComponentsRespectWidth(t *testing.T) {
	for name, th := range allThemes() {
		for _, width := range []int{60, 80, 120} {
			for i, line := range strings.Split(Showcase(th, width), "\n") {
				if got := Width(line); got != width {
					t.Fatalf("%s showcase line %d is %d cells wide, want %d:\n%s", name, i, got, width, ansi.Strip(line))
				}
			}
		}
		for _, width := range []int{5, 6, 12, 40} {
			for _, line := range th.Panel(Panel{Title: "A long panel title", Rows: []string{"a row that is too long"}, Width: width, State: StateFocus}) {
				if got := Width(line); got != max(width, PanelChromeWidth+1) {
					t.Fatalf("%s panel line is %d cells wide, want %d", name, got, width)
				}
			}
			if got := Width(th.HelpBar([]Hint{{"enter", "Run selected"}, {"esc", "Cancel"}, {"?", "Help"}}, width)); got > max(width, 26) {
				t.Fatalf("%s help bar is %d cells wide at width %d", name, got, width)
			}
		}
	}
}

func TestHelpBarShortensLongestLabelsFirst(t *testing.T) {
	hints := []Hint{{"enter", "Run selected"}, {"esc", "Cancel"}, {"?", "Help"}}
	// Keycaps and bracketed keys take the same cells.
	if painted := ansi.Strip(Default().HelpBar(hints, 80)); !strings.HasPrefix(painted, "  enter  Run selected   esc  Cancel   ?  Help") {
		t.Fatalf("painted help bar = %q", painted)
	}
	th := New(Options{Profile: colorprofile.ANSI})
	full := ansi.Strip(th.HelpBar(hints, 80))
	if !strings.HasPrefix(full, " [enter] Run selected  [esc] Cancel  [?] Help") {
		t.Fatalf("help bar = %q", full)
	}
	if HelpBarWidth(hints) != Width(strings.TrimRight(full, " ")) {
		t.Fatalf("HelpBarWidth = %d, rendered %d", HelpBarWidth(hints), Width(strings.TrimRight(full, " ")))
	}
	narrow := ansi.Strip(th.HelpBar(hints, 36))
	for _, key := range []string{"[enter]", "[esc]", "[?]"} {
		if !strings.Contains(narrow, key) {
			t.Fatalf("narrow help bar dropped %s: %q", key, narrow)
		}
	}
	if Width(narrow) != 36 {
		t.Fatalf("narrow help bar is %d cells wide, want 36", Width(narrow))
	}
}

func TestFocusIsVisibleWithoutColor(t *testing.T) {
	th := New(Options{Profile: colorprofile.ASCII})
	focused := ansi.Strip(th.Panel(Panel{Title: "Tasks", Width: 30, State: StateFocus})[0])
	resting := ansi.Strip(th.Panel(Panel{Title: "Tasks", Width: 30})[0])
	if focused == resting || !strings.Contains(focused, th.Sym.Focus+" Tasks") {
		t.Fatalf("focused panel must carry a marker without color:\nfocus: %s\nrest:  %s", focused, resting)
	}
	colored := ansi.Strip(Default().Panel(Panel{Title: "Tasks", Width: 30, State: StateFocus})[0])
	if strings.Contains(colored, th.Sym.Focus) {
		t.Fatalf("colored focus should rely on the accent border, got %s", colored)
	}
	row := th.ListRow("row", 10, StateSelected)
	if use := scanSGR(row); !use.reverse || use.background {
		t.Fatalf("selected row must be bold reverse without color: %q", row)
	}
}

func TestPlainOutputMarksFocusWithGlyphs(t *testing.T) {
	th := New(Options{Profile: colorprofile.NoTTY})
	if got := th.Button("Yes", StateFocus, true); got != "[›Yes ]" {
		t.Fatalf("plain focused button = %q", got)
	}
	if got := th.Button("No", StateNormal, true); got != "[ No ]" {
		t.Fatalf("plain resting button = %q", got)
	}
	if got := th.Tabs([]string{"Runs", "Commands"}, 1); got != "Runs  [Commands]" {
		t.Fatalf("plain tabs = %q", got)
	}
	if got := th.Panel(Panel{Title: "Tasks", Width: 20, State: StateFocus})[0]; !strings.Contains(got, "▸ Tasks") {
		t.Fatalf("plain focused panel = %q", got)
	}
}

func TestDetectProfileHonorsAnyNoColorValue(t *testing.T) {
	base := []string{"TERM=xterm-256color", "COLORTERM=truecolor"}
	for _, value := range []string{"1", "true", "yes", "anything"} {
		if got := DetectProfile(os.Stdout, append([]string{"NO_COLOR=" + value}, base...)); got > colorprofile.ASCII {
			t.Fatalf("NO_COLOR=%s profile = %s, want no color", value, got)
		}
	}
}

func TestDetectASCII(t *testing.T) {
	tests := []struct {
		env  []string
		want bool
	}{
		{nil, false},
		{[]string{"LANG=en_US.UTF-8"}, false},
		{[]string{"LANG=fr_FR.utf8"}, false},
		{[]string{"LANG=C"}, true},
		{[]string{"LANG=en_US.UTF-8", "LC_ALL=POSIX"}, true},
		{[]string{"LANG=C", "LC_CTYPE=en_US.UTF-8"}, false},
		{[]string{"LANG=en_US.UTF-8", "TERM=linux"}, true},
		{[]string{"LANG=en_US.UTF-8", "TERM=dumb"}, true},
		{[]string{"LANG=en_US.UTF-8", "RUNNY_ASCII=1"}, true},
		{[]string{"LANG=en_US.UTF-8", "RUNNY_ASCII=0"}, false},
	}
	for _, test := range tests {
		if got := DetectASCII(test.env); got != test.want {
			t.Fatalf("DetectASCII(%v) = %v, want %v", test.env, got, test.want)
		}
	}
}

func TestParseMode(t *testing.T) {
	for value, want := range map[string]struct {
		mode   Mode
		forced bool
		ok     bool
	}{
		"": {Dark, false, true}, "auto": {Dark, false, true}, "dark": {Dark, true, true},
		"Light": {Light, true, true}, "sepia": {Dark, false, false},
	} {
		mode, forced, ok := ParseMode(value)
		if mode != want.mode || forced != want.forced || ok != want.ok {
			t.Fatalf("ParseMode(%q) = %v %v %v", value, mode, forced, ok)
		}
	}
}

func TestShowcaseGolden(t *testing.T) {
	cases := map[string]*Theme{
		"showcase_dark_80":  Default(),
		"showcase_dark_120": Default(),
		"showcase_ascii_80": New(Options{Profile: colorprofile.ASCII, ASCII: true}),
	}
	for name, th := range cases {
		width := 80
		if strings.HasSuffix(name, "120") {
			width = 120
		}
		got := stripTrailing(ansi.Strip(Showcase(th, width)))
		path := filepath.Join("testdata", name+".golden")
		if *update {
			if err := os.MkdirAll("testdata", 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(got+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read golden (run with -update to create): %v", err)
		}
		if got != strings.TrimRight(string(want), "\n") {
			t.Fatalf("%s golden mismatch (run with -update)\n--- got ---\n%s", name, got)
		}
	}
}

// The styled golden pins the exact SGR output of every component for one
// theme per fidelity level, so palette or attribute changes are reviewed.
func TestShowcaseStyledGolden(t *testing.T) {
	cases := map[string]*Theme{
		"showcase_styled_dark_truecolor": Default(),
		"showcase_styled_light_256":      New(Options{Mode: Light, Profile: colorprofile.ANSI256}),
		"showcase_styled_dark_16":        New(Options{Profile: colorprofile.ANSI}),
		"showcase_styled_mono":           New(Options{Profile: colorprofile.ASCII}),
	}
	for name, th := range cases {
		got := strings.ReplaceAll(Showcase(th, 80), "\x1b", "␛")
		path := filepath.Join("testdata", name+".golden")
		if *update {
			if err := os.MkdirAll("testdata", 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(got+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read golden (run with -update to create): %v", err)
		}
		if got != strings.TrimRight(string(want), "\n") {
			t.Fatalf("%s styled golden mismatch (run with -update)", name)
		}
	}
}

func stripTrailing(value string) string {
	lines := strings.Split(value, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.Join(lines, "\n")
}

func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	la, lb := luminance(t, a), luminance(t, b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func luminance(t *testing.T, hex string) float64 {
	t.Helper()
	var c color.Color = lipgloss.Color(hex)
	r, g, b, _ := c.RGBA()
	channel := func(v uint32) float64 {
		f := float64(v) / 65535
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(r) + 0.7152*channel(g) + 0.0722*channel(b)
}

// xtermHex converts an xterm 256-color index to its hex value.
func xtermHex(t *testing.T, index string) string {
	t.Helper()
	n, err := strconv.Atoi(index)
	if err != nil || n < 16 || n > 255 {
		t.Fatalf("unsupported xterm index %q", index)
	}
	if n >= 232 {
		level := 8 + (n-232)*10
		return fmt.Sprintf("#%02X%02X%02X", level, level, level)
	}
	n -= 16
	steps := []int{0, 95, 135, 175, 215, 255}
	return fmt.Sprintf("#%02X%02X%02X", steps[n/36], steps[(n/6)%6], steps[n%6])
}

func TestListRowStates(t *testing.T) {
	for name, th := range allThemes() {
		t.Run(name, func(t *testing.T) {
			focus := th.ListRow("› Serial execution", 30, StateFocus)
			if use := scanSGR(focus); use.background || use.reverse {
				t.Fatalf("form focus must not fill the row: %q", focus)
			}
			if Width(focus) != 30 {
				t.Fatalf("focus row width = %d, want 30", Width(focus))
			}

			text := "› " + th.Text.Muted.Render("api/") + th.Text.Match.Render("web") + " rest"
			selected := th.ListRow(text, 30, StateSelected)
			if Width(selected) != 30 || ansi.Strip(selected) != PadRight("› api/web rest", 30) {
				t.Fatalf("selected row text = %q", ansi.Strip(selected))
			}
			if !th.plain() && !strings.Contains(selected, th.Text.Match.Render("web")) {
				t.Fatalf("selected row should keep the match highlight: %q", selected)
			}
			if th.HasColor() && strings.Contains(selected, th.Text.Muted.Render("api/")) {
				t.Fatalf("selected row should drop other foreground styles: %q", selected)
			}
		})
	}
}

func TestModalOuterWidthIsExact(t *testing.T) {
	th := Default()
	for _, line := range th.Modal(Modal{Title: "Options", Rows: []string{"row"}, Width: 200, Outer: 61}) {
		if Width(line) != 61 {
			t.Fatalf("modal line width = %d, want 61: %q", Width(line), line)
		}
	}
}
