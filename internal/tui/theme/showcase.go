package theme

import (
	"fmt"
	"strings"
)

// Showcase renders every component in every state, for `runny --showcase`
// and for the golden tests that pin the design system's output.
func Showcase(th *Theme, width int) string {
	width = max(width, MinWidth)
	inner := width - PanelChromeWidth
	var out []string
	section := func(title string, lines ...string) {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, th.Section(title))
		out = append(out, lines...)
	}

	out = append(out, th.Bar(
		th.Text.Title.Render("runny design system")+th.Text.Subtle.Render(th.Sym.Sep())+
			th.Text.Muted.Render(fmt.Sprintf("%s theme, %s, %s", th.Mode, th.Profile, glyphSet(th))),
		"", width))

	section("Color tokens",
		Indent(th.Join(
			th.Text.Body.Render("fg"), th.Text.Muted.Render("fg.muted"), th.Text.Subtle.Render("fg.subtle"),
			th.Text.Border.Render("border"), th.Text.BorderFocus.Render("border.focus"), th.Text.Accent.Render("accent"),
		)),
		Indent(th.Join(
			th.Text.Success.Render("success"), th.Text.Warning.Render("warning"), th.Text.Error.Render("error"),
			th.Text.Info.Render("info"), th.Text.Selection.Render(" selection "), th.Text.Danger.Render(" danger "),
			th.Text.Match.Render("match"),
		)),
	)

	section("Typography",
		Indent(th.Join(
			th.Text.Strong.Render("bold: titles, keys, statuses"),
			th.Text.Disabled.Render("faint: disabled"),
			th.Text.Placeholder.Render("italic: placeholders"),
		)),
		Indent(th.Join(
			th.Text.TabActive.Render("underline: active tab"),
			"reverse: cursor "+th.Text.Cursor.Render("c")+"ell",
		)),
	)

	sym := th.Sym
	symbolLine := func(items ...string) string {
		return Indent(strings.Join(items, Gap(Space2)))
	}
	section("Symbols",
		symbolLine(sym.Success+" success", sym.Failure+" failure", sym.Warning+" warning", sym.Sent+" sent"),
		symbolLine(sym.Running+" running", sym.Queued+" queued", sym.Idle+" idle", sym.Skipped+" skipped", sym.Cancelled+" cancelled"),
		symbolLine(sym.Cursor+" cursor", sym.Checkbox(true, false)+" "+sym.Checkbox(false, true)+" "+sym.Checkbox(false, false)+" checkbox",
			sym.Collapsed+" "+sym.Expanded+" fold", sym.On+" on", sym.Off+" off", sym.Locked+" locked"),
		symbolLine(sym.Up+" "+sym.Down+" "+sym.UpDown+" scroll", sym.Bullet+" all visible", sym.Ellipsis+" truncated", sym.Dash+" empty", sym.Separator+" separator"),
	)

	section("Header / status bar",
		th.Bar(th.Text.Muted.Render("command: ")+th.Text.Title.Render("pnpm test")+th.Text.Muted.Render(sym.Sep()+"targets: 3/4 selected"), "", width),
		th.Bar(th.Join(
			th.Badge(ToneWarning, true, sym.Running, "1 running"),
			th.Badge(ToneInfo, false, sym.Queued, "1 queued"),
			th.Badge(ToneSuccess, true, sym.Success, "2 ok"),
			th.Badge(ToneError, true, sym.Failure, "1 failed"),
			th.Message(ToneInfo, "workers set to 4"),
		), th.Text.Muted.Render("follow:on"), width),
		th.Bar(th.ErrorMessage("no selected targets; press a to select all"), "", width),
	)

	half := (width - Space2) / 2
	section("Panel: normal, focus")
	out = append(out, strings.Split(Columns(
		th.Panel(Panel{Title: "Normal", Rows: []string{"resting border, muted title"}, Width: half}),
		th.Panel(Panel{Title: "Focus", Rows: []string{"accent border, accent bold title"}, Width: half, State: StateFocus}),
	), "\n")...)
	section("Panel: disabled, error")
	out = append(out, strings.Split(Columns(
		th.Panel(Panel{Title: "Disabled", Rows: []string{"behind a modal"}, Width: half, State: StateDisabled}),
		th.Panel(Panel{Title: "Error", Rows: []string{"destructive or failed"}, Width: half, State: StateError}),
	), "\n")...)

	section("Selectable list")
	listRows := []string{
		th.ListRow(th.CursorPrefix(false)+sym.Checkbox(true, false)+" normal row", inner, StateNormal),
		th.ListRow(th.CursorPrefix(true)+sym.Checkbox(true, false)+" selected row (cursor)", inner, StateSelected),
		th.ListRow(th.CursorPrefix(false)+sym.Checkbox(false, true)+" partially checked row", inner, StateNormal),
		th.ListRow(th.CursorPrefix(false)+sym.Checkbox(false, false)+" disabled row", inner, StateDisabled),
		th.ListRow(th.CursorPrefix(false)+sym.Checkbox(false, false)+" a row with a very long label that is truncated with an ellipsis because it cannot fit in the panel", inner, StateNormal),
	}
	out = append(out, th.Panel(Panel{Title: "Tasks", Rows: listRows, Width: width, State: StateFocus})...)

	section("Table")
	columns := []Column{{Title: "TARGET"}, {Title: "STATUS", Width: 11}, {Title: "TIME", Width: 7, Right: true}}
	table := th.Table(Table{Columns: columns, Cursor: 1, Width: inner, Rows: [][]string{
		{"api", th.Badge(ToneWarning, true, th.Spinner(0), "running"), "3s"},
		{"web", th.Badge(ToneSuccess, true, sym.Success, "ok"), "640ms"},
		{"worker", th.Badge(ToneError, true, sym.Failure, "failed"), "1s"},
		{"docs", th.Badge(ToneInfo, false, sym.Queued, "queued"), sym.Dash},
		{"infra", th.Badge(ToneNeutral, false, sym.Cancelled, "cancelled"), sym.Dash},
		{"tools", th.Badge(ToneMuted, false, sym.Skipped, "skipped"), sym.Dash},
		{"site", th.Badge(ToneMuted, false, sym.Idle, "idle"), sym.Dash},
	}})
	out = append(out, th.Panel(Panel{Title: "History", Rows: table, Width: width})...)

	section("Input: focus, selection, overflow, placeholder, error")
	cells := func(text string, cursor, selFrom, selTo int) []InputCell {
		result := make([]InputCell, 0, len(text)+1)
		for i, r := range text {
			result = append(result, InputCell{Text: string(r), Cursor: i == cursor, Selected: i >= selFrom && i < selTo})
		}
		if cursor == len(text) {
			result = append(result, InputCell{Text: " ", Cursor: true})
		}
		return result
	}
	third := (width - 2*Space2) / 3
	out = append(out, strings.Split(Columns(
		th.Input("Filter", th.InputText(cells("api", 3, -1, -1), false, false), third, StateFocus),
		strings.Split(Columns(
			th.Input("Filter", th.InputText(cells("services", 8, 0, 4), false, false), third, StateFocus),
			th.Input("Filter", th.InputText(cells("ices/api/cm", 4, -1, -1), true, true), third, StateFocus),
		), "\n"),
	), "\n")...)
	out = append(out, strings.Split(Columns(
		th.Input("Filter", th.Placeholder("type to filter"), third, StateNormal),
		strings.Split(Columns(
			th.Input("Filter", th.InputText(cells("re:[", 4, -1, -1), false, false), third, StateError),
			th.Input("Filter", "locked", third, StateDisabled),
		), "\n"),
	), "\n")...)

	section("Buttons: normal, focus, danger focus, disabled",
		Indent(Buttons(
			th.Button("Cancel", StateNormal, false),
			th.Button("Confirm", StateFocus, false),
			th.Button("Quit", StateFocus, true),
			th.Button("Locked", StateDisabled, false),
		)),
	)

	section("Tabs",
		Indent(th.Tabs([]string{"1 Execution", "2 Logging", "3 Display"}, 0)),
	)

	section("Modal / confirm")
	confirm := th.Modal(Modal{Title: "Rerun failed", Width: half, Fit: true, Rows: []string{
		"2 failed target(s) will run again.",
		th.Field("command", "pnpm test", 7),
		"",
		Buttons(th.Button("y Confirm", StateFocus, false), th.Button("n Cancel", StateNormal, false)),
	}})
	quitButtons := Buttons(th.Button("Yes", StateNormal, true), th.Button("No", StateFocus, true))
	danger := th.Modal(Modal{Width: half, Fit: true, Danger: true, Rows: []string{
		Center(th.Tone(ToneError, true).Render("Quit runny?"), Width(quitButtons)),
		quitButtons,
	}})
	out = append(out, strings.Split(Columns(confirm, danger), "\n")...)

	section("Toast / notification")
	toasts := Columns(
		th.Toast(ToneSuccess, sym.Success, "Copied to clipboard", third),
		strings.Split(Columns(
			th.Toast(ToneInfo, sym.Sent, "Copy request sent", third),
			th.Toast(ToneError, sym.Warning, "Nothing to copy", third),
		), "\n"),
	)
	out = append(out, strings.Split(toasts, "\n")...)

	section("Spinner / progress",
		Indent("spinner "+th.Tone(ToneWarning, true).Render(strings.Join(sym.Spinner, " "))),
		Indent("progress "+th.Progress(3, 7, 28)),
	)

	section("Empty state")
	out = append(out, th.Panel(Panel{Title: "Tasks", Width: width, Rows: th.EmptyState(
		"No target directories found",
		"runny executes inside child directories of current cwd",
		"create directories or run from a project root",
	)})...)

	section("Error message",
		Indent(th.ErrorMessage("command is empty; press : to edit")),
		Indent(th.Message(ToneWarning, "2 targets cancelled")),
		Indent(th.Message(ToneSuccess, "run finished")),
		Indent(th.Message(ToneInfo, "zoom enabled")),
	)

	section("Help bar",
		th.HelpBar([]Hint{{":", "Command"}, {"space", "Select"}, {"tab", "Output"}, {"?", "Help"}, {"q", "Quit"}}, width),
		th.HelpBar([]Hint{{Label: "SELECT"}, {"y", "Copy"}, {"esc", "Clear"}, {"pgup/pgdn", "Scroll"}, {"?", "Help"}}, width),
		Indent(th.KeyHint("up/down "+sym.Separator+" j/k", "move")+Gap(Space4)+th.KeyHint("enter", "run selected")+Gap(Space4)+th.KeyHint("esc", "close")),
	)

	for i, line := range out {
		out[i] = th.Fit(line, width)
	}
	return strings.Join(out, "\n")
}

func glyphSet(th *Theme) string {
	if th.Unicode {
		return "unicode"
	}
	return "ascii"
}
