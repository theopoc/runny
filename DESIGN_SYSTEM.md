# Runny design system

Every pixel of the TUI is rendered through `internal/tui/theme`. Screens never
build a `lipgloss.Style`, write an escape sequence, or type a status glyph: they
ask the theme for a token or a component. Run `runny --showcase` to see every
component and state in your terminal.

```bash
runny --showcase                 # palette detected from the terminal
runny --showcase --theme light   # force a palette
NO_COLOR=1 runny --showcase      # monochrome
RUNNY_ASCII=1 runny --showcase   # ASCII glyphs
```

## Principles

1. **The terminal owns the background.** `fg`, `bg` and `bg.elevated` are the
   terminal defaults and are never painted. Chrome, panels, modals and messages
   are foreground-only. A fill appears in exactly three places: the current row
   of a selectable list, selected text, and the cursor cell.
2. **One accent.** Violet means "this is where you are": focused border, panel
   title, shortcut keys, the current row. Nothing else uses it.
3. **Color never carries meaning alone.** Every status has a glyph and a word.
   Focus has a bold title, and a `▸` marker when there is no color at all.
4. **Degrade, do not break.** The same screen renders in truecolor, 256 colors,
   16 colors, monochrome (`NO_COLOR`) and plain text (not a terminal), with
   Unicode or ASCII glyphs.
5. **Nothing overflows.** Components take a width and return exactly that
   width. Text that does not fit ends with `…`.
6. **Shortcuts stay on screen.** The last line is always the help bar for the
   current context.

## Tokens

### Colors

`theme.Colors`, resolved for the palette (dark or light) and the color depth.

| Token | Role | Dark | Light | 16-color |
| --- | --- | --- | --- | --- |
| `fg` | body text | terminal default | terminal default | default |
| `fg.muted` | secondary text, labels | `#A9B1C6` | `#3F3F46` | white / bright black |
| `fg.subtle` | hints, placeholders, disabled | `#8B93A7` | `#646B79` | bright black |
| `bg` | screen | terminal default | terminal default | default |
| `bg.elevated` | modals | terminal default | terminal default | default |
| `border` | unfocused panel | `#6B7388` | `#8B93A1` | bright black / white |
| `border.focus` | focused panel, modal | accent | accent | magenta |
| `accent` | focus, keys, titles | `#A78BFA` | `#6D28D9` | bright magenta / magenta |
| `success` | succeeded | `#4ADE80` | `#166534` | bright green / green |
| `warning` | running, needs attention | `#FBBF24` | `#92400E` | bright yellow / yellow |
| `error` | failed, destructive | `#FB7185` | `#BE123C` | bright red / red |
| `info` | queued, notices | `#93C5FD` | `#1D4ED8` | bright blue / blue |
| `selection` | current row, selected text | accent fill, dark text | accent fill, white text | reverse video |

Text tokens meet WCAG AA (4.5:1) on common dark and light backgrounds in
truecolor and 256 colors; text on the selection, error and warning fills does
too. Borders stay above 2.5:1. `theme_test.go` enforces this.

Degradation:

| Terminal | Result |
| --- | --- |
| truecolor | hex values above |
| 256 colors | nearest xterm index, picked by hand per token |
| 16 colors | basic ANSI colors; fills become reverse video |
| `NO_COLOR` set (any value) | no color; bold, faint, underline and reverse only |
| not a terminal, `TERM=dumb` | no escape sequence at all; focus and selection use glyph markers |
| `RUNNY_ASCII=1`, `TERM=linux`, non-UTF-8 locale | ASCII glyph set |

### Spacing

| Token | Cells | Use |
| --- | --- | --- |
| `Space0` | 0 | touching |
| `Space1` | 1 | inside padding of panels, between a key and its label |
| `Space2` | 2 | between panels, columns, hints, buttons; indent |
| `Space4` | 4 | modal margin from the screen edge |

Layout breakpoints: `MinWidth` 60 × `MinHeight` 20 (below: "too small" screen),
`BreakNarrow` 70 (shortest hints), `BreakCompact` 100 (single panel instead of
the split).

### Borders

One border style, rounded, for every role. The role changes the color only.

| Role | Border | Title |
| --- | --- | --- |
| panel | `border` | muted, bold |
| focused panel, modal, input | `border.focus` | accent, bold |
| error input, destructive confirmation, error toast | `error` | error, bold |

ASCII fallback: `+`, `-`, `|`.

### Typography

| Role | Style | Token |
| --- | --- | --- |
| title | bold + accent | `Text.Title` |
| column and section heading | bold + muted | `Text.TitleRest` |
| emphasis | bold | `Text.Strong` |
| secondary | muted | `Text.Muted` |
| hint, disabled | subtle (faint in monochrome) | `Text.Subtle`, `Text.Disabled` |
| placeholder | subtle + italic | `Text.Placeholder` |
| shortcut key | bold + accent | `Text.Key` |
| active tab | bold + underline + accent | `Text.TabActive` |
| cursor cell | reverse | `Text.Cursor` |
| selection | fill (reverse without 256 colors) | `Text.Selection` |

### Symbols

`theme.Symbols`, Unicode with an ASCII fallback for each.

| Meaning | Unicode | ASCII |
| --- | --- | --- |
| success | `✓` | `+` |
| failure, error | `✗` | `x` |
| warning | `⚠` | `!` |
| running | spinner `⠋⠙⠹…` | `\|/-\` |
| queued | `◌` | `.` |
| idle | `○` | `o` |
| skipped | `–` | `-` |
| cancelled | `⊘` | `/` |
| current row | `›` | `>` |
| checkbox | `[●]` `[-]` `[ ]` | `[x]` `[-]` `[ ]` |
| toggle | `●` on, `○` off, `◇` locked | `*`, `o`, `#` |
| tree | `▸` folded, `▾` open | `+`, `-` |
| truncation | `…` | `...` |
| separator | `·` | `\|` |
| scroll | `↑` `↓` `↕` | `^` `v` `^v` |

Statuses are mapped once, in `internal/tui/status.go`: a status has one tone,
one glyph and one label everywhere it appears.

## Components

All components are methods of `*theme.Theme`. They return rendered strings (or
lines) of exactly the requested width. States are `StateNormal`, `StateFocus`,
`StateSelected`, `StateDisabled` and `StateError`.

```go
th := theme.New(theme.Options{Mode: theme.Dark, Profile: colorprofile.TrueColor})
```

Inside the TUI, use the model's theme: `m.th`.

### Header and status bar

```go
th.Bar(left, right, width)                       // one line, left truncated first
th.Join("● 1 running", "✓ 3 ok")                 // parts joined by the separator
th.Badge(theme.ToneSuccess, true, th.Sym.Success, "ok")
```

### Panel

```go
lines := th.Panel(theme.Panel{
	Title: "Tasks", Rows: rows, Width: 40, Height: 12,
	State: theme.StateFocus, // StateNormal, StateFocus, StateError
})
```

Content width is `Width - theme.PanelChromeWidth`; content height is
`Height - theme.PanelChromeHeight`.

### Selectable list

```go
th.CursorPrefix(current) + label                 // "› " or two spaces
th.ListRow(text, width, theme.StateSelected)     // current row of a list: filled
th.ListRow(text, width, theme.StateFocus)        // current control of a form: accent, no fill
th.ListRow(text, width, theme.StateDisabled)
th.Sym.Checkbox(selected, partial)               // [●] [-] [ ]
```

A selected row drops inner colors so it reads as one block. Match highlights
(`Text.Match`) are the exception and stay visible inside the fill.

### Table

```go
columns := []theme.Column{
	{Title: "WHEN", Width: 6},
	{Title: "TARGETS", Width: 7, Right: true},
	{Title: "COMMAND"}, // one flexible column
}
th.TableHeader(columns, width)
th.TableRow(columns, cells, width, theme.StateSelected)
th.Table(theme.Table{Columns: columns, Rows: rows, Cursor: 2, Width: width})
```

### Input

```go
value := th.InputText(cells, hiddenLeft, hiddenRight) // cursor, selection, … overflow markers
th.Input("Filter", value, width, theme.StateFocus)    // StateError for invalid input
th.Placeholder("/ filter")
```

### Button

```go
theme.Buttons(
	th.Button("Yes", theme.StateFocus, true),  // danger: error fill
	th.Button("No", theme.StateNormal, true),
)
```

### Modal and confirmation

```go
th.Modal(theme.Modal{Title: "Rerun failed", Rows: rows, Width: screenWidth})
th.Modal(theme.Modal{Rows: rows, Width: screenWidth, Fit: true, Danger: true})
th.Modal(theme.Modal{Title: "Options", Rows: rows, Outer: 60}) // exact width
theme.Overlay(th.Dim(background), modal, screenWidth)          // centered over dimmed panels
```

### Toast and messages

```go
th.Toast(theme.ToneSuccess, th.Sym.Success, "Copied to clipboard", maxWidth)
th.ErrorMessage("command is empty")          // ✗ command is empty
th.Message(theme.ToneInfo, "selected 3 target(s)")
```

Every action reports its outcome: errors and notices show in the status bar,
clipboard results show as a toast.

### Spinner and progress

```go
th.Spinner(frame)             // advance frame % theme.SpinnerCycle on a tick
th.Progress(done, total, 24)  // ━━━━━─────  5/10
```

Show a spinner for anything that can take more than 200 ms.

### Empty state

```go
th.EmptyState("No target directories found",
	"runny executes inside child directories of current cwd",
	"create directories or run from a project root")
```

### Tabs, sections, fields

```go
th.Tabs([]string{"1 Execution", "2 Logging"}, active)
th.Section("Diagnostic")
th.Field("command", "pnpm test", 8)
th.Rule(width)      // horizontal separator
th.Divider()        // vertical separator between two panes
```

### Help bar

```go
th.HelpBar([]theme.Hint{{Key: "space", Label: "Select"}, {Key: "?", Label: "Help"}}, width)
```

Renders ` [space] Select  [?] Help`. When the bar is too wide, the longest
labels shrink first and keys stay visible. Screens should offer shorter hint
sets for narrow terminals (`fittingHints` in `model.go`) so labels are rarely
truncated.

### Text helpers

```go
th.Truncate(s, width)   // ends with … when cut
th.Fit(s, width)        // truncate and pad right
th.FitLeft(s, width)    // truncate and pad left
th.Between(l, r, width) // left and right at both ends
theme.PadRight, theme.PadLeft, theme.Center, theme.Gap, theme.Indent, theme.Width
```

All helpers are ANSI-aware: widths are measured in terminal cells.

## Keyboard

| Key | Action |
| --- | --- |
| `↑` `↓`, `j` `k` | move in a list |
| `g` `G` | first, last |
| `tab` | next pane or choice |
| `enter` | confirm, run, open |
| `esc` | close the current mode, clear the filter |
| `q` | quit (asks when runs are active) |
| `ctrl+c` | quit confirmation, from anywhere |
| `?` | keymap |
| `/` | filter |
| `:` | command |
| `del`, `x` | cancel the selected run |

A new screen must keep these meanings and list its shortcuts in the help bar.

## Do and do not

| Do | Do not |
| --- | --- |
| `m.th.Text.Muted.Render(x)` | `lipgloss.NewStyle().Foreground(...)` in a screen |
| `m.th.Sym.Failure` | `"✗"`, `"×"` or `"x"` typed in a screen |
| `m.statusView(status)` for any status | a local status-to-color switch |
| `m.th.Truncate(text, width)` | slicing strings or ending with `~` |
| `theme.Space2` | a bare `2` for a gap |
| `StateSelected` for the current row of a list | a fill on a panel, title or message |
| `StateFocus` for the current control of a form | reverse video to show focus |
| a tone plus a glyph plus a word | color as the only signal |
| read `m.th` at render time | cache a rendered style across theme changes |
| add a token or component to `theme` when one is missing | a one-off style at the call site |

## Changing the theme

- Palette values live in `internal/tui/theme/tokens.go`. Change a token and
  every screen follows.
- After a visual change, refresh the snapshots and read the diff:

  ```bash
  go test ./internal/tui/theme -update
  UPDATE_GOLDEN=1 go test ./internal/tui
  ```

- `theme_test.go` rejects a background outside selection styles, a contrast
  below AA, a glyph without an ASCII fallback and a component wider than asked.
  `screens_test.go` renders each screen under every palette and color depth.
