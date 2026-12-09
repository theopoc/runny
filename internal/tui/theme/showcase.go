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

	section("Surfaces: card, well, raised, high, current row",
		th.On(SurfaceCard, Indent("card: bars and cards"), width),
		th.On(SurfaceWell, Indent("well: output, details, inputs"), width),
		th.On(SurfaceRaised, Indent("raised: modals, keycaps, chips")+Gap(Space2)+th.Text.Subtle.Render("faint text is lifted"), width),
		th.On(SurfaceHigh, Indent("high: resting buttons on a modal"), width),
		th.ListRow(Indent("current row of a list")+Gap(Space2)+th.Text.Muted.Render("muted text is lifted"), width, StateSelected),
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
			sym.Collapsed+" "+sym.Expanded+" fold", sym.Prompt+" prompt", sym.CursorBar+" current", sym.On+" on", sym.Off+" off", sym.Locked+" locked"),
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

	section("Screen header, progress, counters",
		th.Header(Header{App: "runny", Tabs: []HeaderTab{{"1", "Run"}, {"2", "History"}, {"3", "Options"}},
			Right: th.Text.Muted.Render("~/work/acme"), Width: width}),
		th.On(SurfaceCard, th.Between(
			Gap(Space1)+th.Text.Accent.Render(sym.Prompt)+Gap(Space1)+th.Text.Strong.Render("pnpm test"),
			th.Capsules(th.Chip("parallel"), th.Chip("workers auto"))+Gap(Space1), width), width),
		th.Segments([]Segment{{ToneSuccess, 5}, {ToneError, 2}, {ToneWarning, 1}, {ToneSubtle, 2}}, width),
		th.Between(th.Capsules(
			th.Pill(ToneInfo, th.Spinner(0)+" 1 running"), th.Pill(ToneSuccess, sym.Success+" 5 ok"),
			th.Pill(ToneError, sym.Failure+" 2 failed"), th.Pill(ToneWarning, sym.Cancelled+" 1 cancelled"),
			th.Pill(ToneSubtle, sym.Queued+" 2 queued"),
		), th.Text.Muted.Render("3s elapsed"), width),
		Indent("meter: "+th.Meter(1, 4, false)+Gap(Space1)+th.Meter(3, 4, false)+Gap(Space1)+th.Meter(4, 4, true))+
			Gap(Space2)+"keycap: "+th.Keycap("enter")+Gap(Space1)+th.Keycap("?")+
			Gap(Space2)+"value: "+th.Pill(ToneAccent, "auto")+Gap(Space1)+th.Pill(ToneSubtle, sym.Off+" off"),
		th.InputRow("/", "pack"+th.Text.Cursor.Render(" "), width, StateFocus),
		th.InputRow("/", "re:["+th.Text.Cursor.Render(" "), width, StateError),
	)

	half := (width - Space2) / 2
	section("Panel: card with meta and aside, well")
	out = append(out, strings.Split(Columns(
		th.Panel(Panel{Title: "Targets", Meta: th.Text.Subtle.Render("8 of 10"), Aside: th.Text.Subtle.Render("/ filter"),
			Rows: []string{"", "a card on the surface"}, Width: half, State: StateFocus}),
		th.Panel(Panel{Title: "Output", Meta: "apps/web" + Gap(Space2) + th.Pill(ToneError, "failed"),
			Rows: []string{"", "a recessed well"}, Width: half, Well: true}),
	), "\n")...)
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
	confirmBody := "2 failed targets will run again."
	confirm := th.Modal(Modal{Title: "Rerun failed", Width: half, Fit: true, Rows: []string{
		confirmBody,
		th.Field("command", "pnpm test", 7),
		"",
		Center(Buttons(th.Button("y Rerun", StateFocus, false), th.Button("n Cancel", StateNormal, false)), Width(confirmBody)),
	}})
	quitBody := "3 targets are still running."
	danger := th.Modal(Modal{Title: "Quit runny?", Width: half, Fit: true, Danger: true, Rows: []string{
		quitBody,
		"",
		Center(Buttons(th.Button("y Quit", StateFocus, true), th.Button("n Stay", StateNormal, false)), Width(quitBody)),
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
