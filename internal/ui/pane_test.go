package ui

import (
	"strings"
	"testing"

	"lj/internal/config"
	"lj/internal/jj"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestFooterPriorities(t *testing.T) {
	a := &app{footerWidth: 80, previewView: textView(), refs: listView(false), journal: listView(false)}
	a.views[preview], a.views[history], a.views[status] = a.previewView, a.journal, textView()
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.workingFiles.entries = []jj.File{{Path: "file.txt"}}
	a.workingFiles.render()
	view := textView().SetDynamicColors(true)
	check := func(p pane, prefix string) {
		t.Helper()
		a.focus = p
		markup := a.footerText()
		got := view.SetText(markup).GetText(true)
		if !strings.HasPrefix(got, prefix) || !strings.HasSuffix(got, "Help: ?") || tview.TaggedStringWidth(markup) > a.footerWidth {
			t.Fatalf("%s: want %q first, got %q", paneNames[p], prefix, got)
		}
	}
	check(files, "Collapse: <enter> | Patch: p | Mark: <space> | Commit: c")
	a.workingFiles.collapsed["."] = true
	a.workingFiles.render()
	check(files, "Expand: <enter> | Patch: p")
	delete(a.workingFiles.collapsed, ".")
	a.workingFiles.render()
	a.workingFiles.list.SetCurrentItem(1)
	check(files, "Open: <enter> | Patch: p | Mark: <space> | Commit: c | Amend: a")
	a.workspacesActive = true
	check(files, "Switch: <space> | New: n")
	check(bookmarks, "History: <enter> | Checkout: <space>")
	a.refHistory = &changeHistory{list: revisionListView()}
	check(bookmarks, "Files: <enter> | Patch: p | Back: <esc>")
	check(changes, "Files: <enter> | Patch: p | New: n | Edit: e | Mark: <space> | Find: /")
	a.revisionFiles[changes] = a.newFileBrowser(changes, "Empty")
	check(changes, "Open: <enter> | Patch: p | Mark: <space> | Tree: V")
	a.revisionFiles[changes].tree = true
	check(changes, "Open: <enter> | Patch: p | Mark: <space> | Changes: V")
	a.revisionFiles[changes] = nil
	a.operationLog.active = true
	check(changes, "Find: / | Tabs: [ ] | Undo last: u")
	check(status, "Files: <enter> | Refresh: Ctrl+R")
	check(history, "Details: <enter> | Find: /")
	a.evolutionLog.active = true
	check(history, "Find: / | Tabs: [ ]")
	a.previewHunks, a.previewFiles = []int{5}, []int{1, 10}
	check(preview, "Hunks: j/k | Files: n/p")
	a.reviewList = a.refs
	check(preview, "Focus: Tab | Back: <esc> | Hunks: j/k | Files: n/p")
	a.filters[preview] = "test"
	check(preview, "Matches: n/p | Clear: <esc>")
	a.textSelection[preview].active = true
	check(preview, "Copy: y | Done: <esc>")
}

func TestThemeRendering(t *testing.T) {
	defer func() { configureSelection(config.SelectionSettings{}); configureColors(nil) }()
	configureSelection(config.SelectionSettings{})
	configureColors(map[string]any{"badge": "#c0a060", "badge_dim": false, "active_border": "blue", "metadata": "aqua", "cursor_background": int64(42)})
	if cursorBackground != tcell.PaletteColor(42) || markedBackground != tcell.PaletteColor(234) {
		t.Fatal("partial theme changed omitted defaults")
	}
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(60, 6)
	a := &app{follow: config.BookmarkSettings{FollowNearest: true}, snapshot: jj.Snapshot{Changes: []jj.Change{{ID: "working", Working: true}}, Bookmarks: []jj.Ref{{Name: "main", Target: "working"}}}}
	view := tview.NewTextView().SetDynamicColors(true).SetText("Working copy" + a.followLabel())
	stylePanel(view, "Theme", true, false)
	view.SetRect(0, 0, 60, 6)
	view.Draw(screen)
	_, _, style, _ := screen.GetContent(0, 0)
	fg, _, _ := style.Decompose()
	if fg != tcell.ColorBlue {
		t.Fatal("active border override not rendered")
	}
	found := false
	for y := 1; y < 5; y++ {
		for x := 1; x < 59; x++ {
			ch, _, style, _ := screen.GetContent(x, y)
			fg, _, attrs := style.Decompose()
			if ch == '[' {
				found = true
				if fg != tcell.GetColor("#c0a060") || attrs&tcell.AttrDim != 0 {
					t.Fatalf("badge style: %v", style)
				}
			}
		}
	}
	if !found {
		t.Fatal("follow badge not rendered")
	}
	configureColors(nil)
	if badgeTag() != "[yellow::d]" || uiColors["active_border"] != tcell.ColorGreen {
		t.Fatal("defaults not restored")
	}
}

func TestMousePaneSelectionAndScroll(t *testing.T) {
	a := &app{screen: tview.NewApplication(), footer: textView(), previewView: textView(), busy: true, focus: files, source: files}
	for p := range a.views {
		a.views[p] = listView(false)
		a.views[p].SetRect(int(p)*20, 0, 20, 8)
	}
	a.log = revisionListView()
	a.views[changes] = a.log
	a.log.SetRect(80, 0, 20, 8)
	a.log.ShowSecondaryText(true)
	a.log.AddItem("first", "first detail", 0, nil).AddItem("second", "second detail", 0, nil)
	a.changesShown = []jj.Change{{ID: "first", Change: "first"}, {ID: "second", Change: "second"}}
	a.titles()
	click := tcell.NewEventMouse(84, 4, tcell.Button1, 0)
	if event, action := a.mouse(click, tview.MouseLeftClick); event != nil || action != tview.MouseConsumed {
		t.Fatal("pane click not consumed")
	}
	if a.focus != changes || a.source != changes || a.screen.GetFocus() != a.log || a.log.GetCurrentItem() != 1 {
		t.Fatal("click did not select the second commit and update owning pane")
	}
	if !strings.Contains(a.previewText, "second") {
		t.Fatal("mouse selection left Preview on the old commit")
	}
	a.mouse(tcell.NewEventMouse(84, 4, tcell.WheelUp, 0), tview.MouseScrollUp)
	if a.log.GetCurrentItem() != 0 || !strings.Contains(a.previewText, "first") {
		t.Fatal("wheel did not move selection and Preview")
	}
	a.input = tview.NewInputField()
	if event, _ := a.mouse(click, tview.MouseLeftClick); event != click || a.log.GetCurrentItem() != 0 {
		t.Fatal("mouse capture bypassed the input overlay")
	}
	a.input = nil
	a.zoomed = true
	outside := tcell.NewEventMouse(44, 4, tcell.Button1, 0)
	a.mouse(outside, tview.MouseLeftClick)
	if a.focus != changes {
		t.Fatal("zoomed view routed click to a hidden pane")
	}
}

func TestPaneStyle(t *testing.T) {
	box := tview.NewBox()
	for _, tc := range []struct {
		active, search bool
		color          tcell.Color
		attr           tcell.AttrMask
	}{
		{false, false, tcell.ColorGray, tcell.AttrNone},
		{false, true, tcell.ColorGray, tcell.AttrNone},
		{true, false, tcell.ColorGreen, tcell.AttrBold},
		{true, true, tcell.ColorAqua, tcell.AttrBold},
	} {
		stylePanel(box, "[3] Bookmarks", tc.active, tc.search)
		if box.GetTitle() != " "+tview.Escape("[3] Bookmarks")+" " {
			t.Fatalf("unexpected title: %q", box.GetTitle())
		}
		if box.GetBorderColor() != tc.color || box.GetBorderAttributes() != tc.attr {
			t.Fatalf("incorrect border for %+v", tc)
		}
	}
}

func TestPaneTabSelectionThroughLayout(t *testing.T) {
	for _, name := range []string{"local bookmarks", "remotes", "tags", "operation log"} {
		t.Run(name, func(t *testing.T) {
			screen := tcell.NewSimulationScreen("")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(120, 40)
			a := &app{
				screen: tview.NewApplication(), footer: textView(), previewView: textView(), statusView: textView(),
				body: tview.NewFlex(), left: tview.NewFlex(), right: tview.NewFlex(), height: 40,
				refs: listView(false), log: revisionListView(), journal: listView(false), busy: true, source: files,
			}
			a.workingFiles = a.newFileBrowser(files, "No files")
			a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
			a.snapshot.Bookmarks = []jj.Ref{{Name: "topic", Target: "abc"}, {Name: "topic", Remote: "origin", Target: "abc", Tracked: true}}
			a.snapshot.Tags = []jj.Ref{{Name: "v1", Target: "abc"}}
			p := bookmarks
			switch name {
			case "remotes":
				a.tab = 1
			case "tags":
				a.tab = 2
			case "operation log":
				p = changes
				a.operationLog.active = true
				a.nativeLog(p)
				a.operationLog.operations = []jj.Operation{{ID: "abc", Label: "\x1b[35mabc\x1b[0m operation", Current: true}}
				a.renderOperations()
			}
			a.renderRefs()
			a.setFocus(p)
			a.body.SetRect(0, 0, 120, 39)
			list, ok := a.view(p).(*styledList)
			if !ok {
				t.Fatalf("pane uses %T, not shared list", a.view(p))
			}
			list.SetSelectedStyle(tcell.StyleDefault)
			a.body.Draw(screen)
			x, y, width, _ := list.GetInnerRect()
			native := make([]tcell.Style, width)
			for col := range native {
				_, _, native[col], _ = screen.GetContent(x+col, y)
			}
			a.titles()
			a.body.Draw(screen)
			for col, style := range native {
				_, _, got, _ := screen.GetContent(x+col, y)
				want := style.Background(tcell.PaletteColor(238)).Reverse(false)
				if got != want {
					t.Fatalf("cell (%d,%d): style %v, want %v", x+col, y, got, want)
				}
			}
		})
	}
}

func TestFocusedPaneExpansion(t *testing.T) {
	for _, tc := range []struct {
		active            pane
		height, refs, log int
		want              sideSizes
	}{
		{bookmarks, 30, 2, 30, sideSizes{4, 2, 3}},
		{bookmarks, 30, 30, 30, sideSizes{4, 4, 2}},
		{changes, 30, 30, 30, sideSizes{4, 2, 5}},
		{preview, 30, 30, 30, sideSizes{4, 2, 3}},
		{changes, 15, 30, 30, sideSizes{4, 2, 3}},
	} {
		if got := expandedSideSizes(tc.active, tc.height, tc.refs, tc.log); got != tc.want {
			t.Fatalf("%+v: got %+v", tc, got)
		}
	}
}

func TestSuggestedInputLayout(t *testing.T) {
	for _, candidates := range [][]string{nil, {"first.go", "second.go", "third.go", "fourth.go", "fifth.go", "sixth.go"}} {
		a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView()}
		for p := range a.views {
			a.views[p] = listView(false)
		}
		got := ""
		a.suggestedInput("Filter", "", candidates, func(value string) { got = value })
		screen := tcell.NewSimulationScreen("")
		if err := screen.Init(); err != nil {
			t.Fatal(err)
		}
		defer screen.Fini()
		for _, height := range []int{24, 16} {
			screen.SetSize(100, height)
			a.pages.SetRect(0, 0, 100, height)
			a.pages.Draw(screen)
			var text strings.Builder
			for y := 0; y < height; y++ {
				for x := 0; x < 100; x++ {
					r, _, _, _ := screen.GetContent(x, y)
					text.WriteRune(r)
				}
				text.WriteByte('\n')
			}
			if len(candidates) == 0 {
				if strings.Contains(text.String(), "Suggestions") || strings.Contains(text.String(), "No suggestions") {
					t.Fatal("input without candidates displays suggestion UI")
				}
				for _, want := range []string{"Enter text to search for.", "Search text:", "Esc Cancel"} {
					if !strings.Contains(text.String(), want) {
						t.Fatalf("standard input form missing %q", want)
					}
				}
				if a.input.(*tview.InputField).GetLabel() != "" {
					t.Fatal("filter bypassed the shared form layout with an inline label")
				}
			} else {
				for _, candidate := range candidates[:5] {
					if !strings.Contains(text.String(), candidate) {
						t.Fatalf("height %d: suggestion %q is not visible", height, candidate)
					}
				}
			}
		}
		if len(candidates) == 0 {
			field := a.input.(*tview.InputField)
			field.SetText("changed text")
			field.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
			if got != "changed text" || a.input != nil {
				t.Fatal("plain filter input did not apply and close")
			}
		}
	}
}

func TestVersionInCommandLogBorder(t *testing.T) {
	const version = "v0.2-1-qpstuvwx"
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView()}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.initCommandLog(version)
	view := a.journal
	a.views[history] = view
	a.entries = []logEntry{{short: strings.Repeat("log ", 15)}}
	a.help()
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	for _, width := range []int{72, 52, 35} {
		view.SetRect(2, 1, width, 4)
		view.Draw(screen)
		var border []rune
		for x := 3; x < 2+width-1; x++ {
			ch, _, _, _ := screen.GetContent(x, 1)
			border = append(border, ch)
		}
		got := string(border)
		if !strings.HasPrefix(got, " [5]─Command Log") || a.journalWidth != width-2 || view.GetItemCount() == 0 {
			t.Errorf("width %d: missing left title in %q", width, got)
		}
		if width == 35 && strings.Contains(got, version) || width != 35 && !strings.HasSuffix(got, " "+version+" ") {
			t.Errorf("width %d: unexpected version placement in %q", width, got)
		}
	}
	if got := a.modal.title; got != "Help" {
		t.Errorf("Help title = %q, want Help", got)
	}
}

func TestCreateWorkspaceInputLayout(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView()}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.createWorkspace()
	field, ok := a.input.(*tview.InputField)
	if !ok || field.GetLabel() != "" {
		t.Fatal("workspace input should be on its own line")
	}
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(100, 30)
	a.pages.SetRect(0, 0, 100, 30)
	a.pages.Draw(screen)
	labelY := -1
	for y := 0; y < 30; y++ {
		var row strings.Builder
		for x := 0; x < 100; x++ {
			ch, _, _, _ := screen.GetContent(x, y)
			row.WriteRune(ch)
		}
		if strings.Contains(row.String(), "Destination Directory:") {
			labelY = y
		}
	}
	x, y, _, _ := field.GetRect()
	if labelY < 0 || y <= labelY {
		t.Fatal("destination input is not below its label")
	}
	_, _, style, _ := screen.GetContent(x, y)
	_, background, _ := style.Decompose()
	if background != tcell.ColorDefault {
		t.Fatalf("workspace input background = %v", background)
	}
	field.InputHandler()(tcell.NewEventKey(tcell.KeyEsc, 0, 0), nil)
	if a.input != nil {
		t.Fatal("Escape did not cancel workspace input")
	}
}

func TestMinimizeAllPanels(t *testing.T) {
	a := &app{
		screen: tview.NewApplication(), footer: textView(), previewView: textView(), statusView: textView(),
		body: tview.NewFlex(), left: tview.NewFlex().SetDirection(tview.FlexRow), right: tview.NewFlex().SetDirection(tview.FlexRow),
		refs: listView(false), log: revisionListView(), journal: listView(false), height: 48, busy: true,
	}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.workspaceList = listView(false)
	a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
	a.bindings = a.defaultBindings()
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(180, 48)
	a.body.SetRect(0, 0, 180, 48)
	draw := func() { a.layout(); a.titles(); a.body.Draw(screen) }
	height := func(p pane) int { _, _, _, h := a.view(p).GetRect(); return h }
	press := func() {
		if a.keys(tcell.NewEventKey(tcell.KeyRune, '-', 0)) != nil {
			t.Fatal("minimize binding not handled")
		}
		draw()
	}
	for p := preview; p < global; p++ {
		a.setFocus(p)
		draw()
		if height(p) <= 2 {
			t.Fatalf("panel %d not initially expanded", p)
		}
		press()
		if !a.minimized[p] || height(p) != 2 {
			t.Fatalf("panel %d did not minimize: height %d", p, height(p))
		}
		if !strings.Contains(a.footerText(), "Expand") {
			t.Fatal("restore footer missing")
		}
		column := a.left
		if p == preview || p == history {
			column = a.right
		}
		drawText := strings.Builder{}
		x, y, width, _ := a.view(p).GetRect()
		for col := x; col < x+width; col++ {
			r, _, _, _ := screen.GetContent(col, y)
			drawText.WriteRune(r)
		}
		if !strings.Contains(drawText.String(), "Minimized (-)") {
			t.Fatalf("panel %d title: %s", p, drawText.String())
		}
		if column.GetItemCount() < 2 {
			t.Fatal("minimize removed sibling panels")
		}
		press()
		if a.minimized[p] || height(p) <= 2 {
			t.Fatalf("panel %d did not restore", p)
		}
	}
	a.setFocus(bookmarks)
	for _, minimized := range []bool{false, true} {
		a.minimized[changes] = minimized
		draw()
		before, original := height(bookmarks), height(changes)
		a.showBookmarkHistory(jj.Ref{Name: "main"}, nil)
		draw()
		if height(changes) != 2 || (!minimized && height(bookmarks) <= before) {
			t.Fatalf("bookmark history height %d (was %d), Changes height %d", height(bookmarks), before, height(changes))
		}
		a.keys(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
		draw()
		if a.refHistory != nil || height(changes) != original || height(bookmarks) != before {
			t.Fatalf("Esc did not restore layout with Changes minimized=%v", minimized)
		}
	}
	a.minimized[changes] = false
	for _, variant := range []string{"workspaces", "revision files", "bookmark history", "operations", "evolution"} {
		t.Run(variant, func(t *testing.T) {
			p := files
			switch variant {
			case "workspaces":
				a.workspacesActive = true
			case "revision files":
				p = changes
				a.revisionFiles[p] = a.newFileBrowser(p, "No files")
			case "bookmark history":
				p = bookmarks
				a.refHistory = &changeHistory{list: revisionListView()}
			case "operations":
				p = changes
				a.revisionFiles[p] = nil
				a.operationLog.active = true
			case "evolution":
				p = history
				a.evolutionLog.active = true
			}
			a.setFocus(p)
			press()
			if height(p) != 2 {
				t.Fatalf("%s did not minimize", variant)
			}
			press()
			if height(p) <= 2 {
				t.Fatalf("%s did not restore", variant)
			}
		})
	}
	a.focus = files
	press()
	a.focus = preview
	press()
	if !a.minimized[files] || !a.minimized[preview] {
		t.Fatal("panel minimize states are not independent")
	}
	a.zoomed = true
	draw()
	if height(preview) <= 2 {
		t.Fatal("zoom must take precedence over minimize")
	}
	a.zoomed = false
	a.narrow = true
	draw()
	if height(preview) <= 2 {
		t.Fatal("narrow layout must take precedence over minimize")
	}
}

func TestTextPaneVisualCopy(t *testing.T) {
	for _, p := range []pane{preview, status, history} {
		t.Run(paneNames[p], func(t *testing.T) {
			a := &app{focus: p, footer: textView()}
			a.bindings = a.defaultBindings()
			for i := range a.views {
				a.views[i] = listView(false)
			}
			view := textView().SetDynamicColors(true).SetText("zero\n[red]one[-]\ntwo\nthree\nfour\nfive")
			view.SetBorder(true).SetRect(0, 0, 30, 5)
			a.views[p] = view
			if p == history {
				a.evolutionLog = nativeLog{active: true, view: view}
			}
			var copied string
			a.clipboard = func(text string) error { copied = text; return nil }
			press := func(key tcell.Key, r rune) {
				t.Helper()
				if a.keys(tcell.NewEventKey(key, r, 0)) != nil {
					t.Fatalf("unhandled key %v %q", key, r)
				}
			}
			press(tcell.KeyRune, 'j')
			press(tcell.KeyRune, 'v')
			press(tcell.KeyDown, 0)
			press(tcell.KeyRune, 'j')
			press(tcell.KeyRune, 'k')
			press(tcell.KeyRune, 'y')
			if copied != "one\ntwo" {
				t.Fatalf("copied %q", copied)
			}
			screen := tcell.NewSimulationScreen("")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(30, 5)
			view.Draw(screen)
			a.drawTextSelection(screen)
			offset, _ := view.GetScrollOffset()
			_, _, style, _ := screen.GetContent(1, 2-offset)
			if fg, bg, _ := style.Decompose(); fg != tcell.ColorRed || bg != cursorBackground {
				t.Fatalf("selected text style = %v", style)
			}
			press(tcell.KeyRune, 'v')
			if a.textSelection[p].active {
				t.Fatal("v did not stop selection")
			}
			press(tcell.KeyRune, 'v')
			press(tcell.KeyEnd, 0)
			press(tcell.KeyRune, 'y')
			if copied != "two\nthree\nfour\nfive" {
				t.Fatalf("scrolled selection copied %q", copied)
			}
			press(tcell.KeyEscape, 0)
			if a.textSelection[p].active || a.focus != p {
				t.Fatal("Esc did not clear selection in place")
			}
		})
	}
}

func TestTextPaneMultilineCopy(t *testing.T) {
	for _, p := range []pane{preview, status, history} {
		t.Run(paneNames[p], func(t *testing.T) {
			a := &app{screen: tview.NewApplication(), footer: textView(), focus: p}
			for i := range a.views {
				a.views[i] = listView(false)
			}
			view := textView().SetDynamicColors(true)
			view.SetText("[red]one[-]\ntwo [literal[]\nthree\nfour\nfive")
			view.SetBorder(true)
			view.SetRect(0, 0, 30, 5)
			a.views[p] = view
			if p == history {
				a.evolutionLog = nativeLog{active: true, view: view}
			}
			a.bindings = a.defaultBindings()
			var copied string
			a.clipboard = func(text string) error { copied = text; return nil }
			screen := tcell.NewSimulationScreen("")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(40, 10)
			view.Draw(screen)
			press := func(key tcell.Key, ch rune, mod tcell.ModMask) {
				if a.keys(tcell.NewEventKey(key, ch, mod)) != nil {
					t.Fatalf("unhandled key %v", key)
				}
			}
			press(tcell.KeyDown, 0, tcell.ModShift)
			view.Draw(screen)
			a.drawTextSelection(screen)
			for y := 1; y <= 2; y++ {
				_, _, style, _ := screen.GetContent(1, y)
				_, bg, _ := style.Decompose()
				want := tcell.PaletteColor(238)
				if bg != want {
					t.Fatalf("line %d not highlighted: %v", y, bg)
				}
			}
			_, _, style, _ := screen.GetContent(1, 1)
			fg, _, _ := style.Decompose()
			if fg != tcell.ColorRed {
				t.Fatal("selection must retain text foreground")
			}
			press(tcell.KeyRune, 'y', 0)
			if copied != "one\ntwo [literal]" {
				t.Fatalf("copied %q", copied)
			}
			press(tcell.KeyDown, 0, tcell.ModShift)
			press(tcell.KeyUp, 0, tcell.ModShift)
			press(tcell.KeyRune, 'y', 0)
			if copied != "one\ntwo [literal]" {
				t.Fatal("shrinking selection failed")
			}
			press(tcell.KeyEscape, 0, 0)
			if a.textSelection[p].active || a.focus != p {
				t.Fatal("Esc must clear selection before leaving pane")
			}
			view.ScrollTo(2, 0)
			view.Draw(screen)
			press(tcell.KeyUp, 0, tcell.ModShift)
			press(tcell.KeyRune, 'y', 0)
			if copied != "two [literal]\nthree" {
				t.Fatalf("upward selection: %q", copied)
			}
			press(tcell.KeyEscape, 0, 0)
			view.ScrollTo(0, 0)
			view.Draw(screen)
			for i := 0; i < 4; i++ {
				press(tcell.KeyDown, 0, tcell.ModShift)
			}
			press(tcell.KeyRune, 'y', 0)
			if copied != "one\ntwo [literal]\nthree\nfour\nfive" {
				t.Fatalf("selection across scrolling: %q", copied)
			}
			view.SetText("replacement")
			a.drawTextSelection(screen)
			if a.textSelection[p].active {
				t.Fatal("changed contents must clear stale selection")
			}
		})
	}
}

func TestPaneSearch(t *testing.T) {
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(100, 14)
	for _, tc := range []struct {
		name string
		p    pane
	}{
		{"Bookmarks", bookmarks}, {"Remotes", bookmarks}, {"Tags", bookmarks}, {"BookmarkHistory", bookmarks},
		{"Changes", changes}, {"Operations", changes}, {"RevisionFiles", changes}, {"Tree", bookmarks},
		{"Files", files}, {"Workspaces", files}, {"CommandLog", history}, {"Evolution", history}, {"Status", status},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), previewView: textView(), statusView: textView(),
				body: tview.NewFlex(), left: tview.NewFlex(), right: tview.NewFlex(), refs: listView(false), log: revisionListView(), journal: listView(false), busy: true, zoomed: true, source: changes}
			a.workingFiles = a.newFileBrowser(files, "No files")
			a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
			a.bindings = a.defaultBindings()
			rows := []jj.Change{{ID: "wc", Change: "first", Description: "other", Working: true}, {ID: "abc", Change: "second", Description: "Foo.bar"}}
			a.snapshot.Changes = rows
			a.snapshot.Bookmarks = []jj.Ref{{Name: "Foo.bar", Target: "abc"}, {Name: "Foo.bar", Target: "abc", Remote: "origin"}}
			a.snapshot.Tags = []jj.Ref{{Name: "Foo.bar", Target: "abc"}}
			a.snapshot.BookmarkGraph = rows
			paths := []jj.File{{Path: "a"}, {Path: "日本Foo.bar"}}
			a.focus = tc.p
			switch tc.name {
			case "Bookmarks", "Remotes", "Tags":
				if tc.name == "Remotes" {
					a.tab = 1
				} else if tc.name == "Tags" {
					a.tab = 2
				}
				a.renderRefs()
			case "BookmarkHistory", "Tree":
				a.showBookmarkHistory(a.snapshot.Bookmarks[0], rows)
				if tc.name == "Tree" {
					a.showRevisionFiles(rows[0], paths, true)
				}
			case "Changes":
				a.foldedAt, a.foldedCount, a.foldedChanges = "wc", 1, rows[:1]
				a.renderChanges()
			case "Operations":
				a.operationLog.active = true
				a.nativeLog(changes).operations = []jj.Operation{{ID: "one", Label: "other"}, {ID: "two", Label: "Foo.bar"}}
				a.renderOperations()
			case "RevisionFiles":
				a.showRevisionFiles(rows[0], paths, false)
			case "Files":
				a.workingFiles.entries = paths
				a.workingFiles.render()
			case "Workspaces":
				a.workspaceList, a.workspacesActive = listView(false), true
				a.snapshot.Workspaces = []jj.Workspace{{Name: "other"}, {Name: "Foo.bar"}}
				a.renderWorkspaces()
			case "CommandLog":
				a.entries = []logEntry{{short: "Foo.bar"}, {short: "other"}}
				a.renderHistory()
			case "Evolution":
				a.evolutionLog.active, a.evolutionLog.text = true, "Foo.bar foo.bar"
				a.renderText(history)
			case "Status":
				a.statusText = "Foo.bar foo.bar"
				a.renderText(status)
			}
			a.setFocus(tc.p)
			view := a.view(tc.p)
			view.SetRect(0, 0, 100, 14)
			press := func(key tcell.Key, ch rune) {
				if e := a.keys(tcell.NewEventKey(key, ch, 0)); e != nil {
					a.screen.GetFocus().InputHandler()(e, nil)
				}
			}
			search := func(q string) {
				press(tcell.KeyRune, '/')
				for _, ch := range q {
					press(tcell.KeyRune, ch)
				}
				press(tcell.KeyEnter, 0)
				if a.input != nil || a.screen.GetFocus() != view || a.view(tc.p) != view || a.filter(tc.p) != q {
					t.Fatalf("Enter changed view or lost query %q", q)
				}
			}
			search("foo.bar")
			screen.Clear()
			view.Draw(screen)
			a.drawTextSelection(screen)
			if list, ok := view.(*styledList); ok {
				count := 0
				for y := 1; y < 13; y++ {
					for x := 1; x < 99; x++ {
						_, _, style, _ := screen.GetContent(x, y)
						_, _, attrs := style.Decompose()
						if attrs&tcell.AttrUnderline != 0 && style.GetUnderlineColor() == uiColors["search"] {
							count++
						}
					}
				}
				want := 7
				if tc.name == "Changes" || tc.name == "BookmarkHistory" {
					want *= 4
				}
				if count != want {
					t.Fatalf("highlighted %d cells, want %d", count, want)
				}
				if tc.name == "Bookmarks" && (a.refHistory != nil || len(a.refsShown) != 1 || a.ref().Name != "Foo.bar") {
					t.Fatal("search must filter without drilling down")
				}
				press(tcell.KeyEsc, 0)
				if list.search != nil || list.GetCurrentItem() != 0 {
					t.Fatal("Esc did not restore list selection")
				}
			} else {
				if len(a.matches[tc.p]) != 2 {
					t.Fatal("expected two occurrences on one line")
				}
				press(tcell.KeyRune, 'n')
				view.Draw(screen)
				a.drawTextSelection(screen)
				_, _, style, _ := screen.GetContent(9, 1)
				if _, bg, _ := style.Decompose(); bg != uiColors["search"] {
					t.Fatal("next occurrence not highlighted")
				}
				press(tcell.KeyRune, 'N')
				if a.textMatch[tc.p] != 0 {
					t.Fatal("previous match not selected")
				}
				press(tcell.KeyEsc, 0)
			}
			if a.view(tc.p) != view || a.filter(tc.p) != "" {
				t.Fatal("Esc should clear the query without leaving the view")
			}
			if tc.name == "Changes" && (a.foldedAt != "wc" || len(a.changesShown) != 1) {
				t.Fatal("Esc lost folded history")
			}
			if tc.name == "Bookmarks" {
				search("working")
				press(tcell.KeyEnter, 0)
				if a.focus != files {
					t.Fatal("filtered working-copy row did not open Files")
				}
			}
		})
	}
}

func TestPreviewSearchHighlights(t *testing.T) {
	a := &app{focus: preview, previewView: textView().SetDynamicColors(true), footer: textView(), previewText: "[red]Foo[-] foo\n日本\tFOO\n" + strings.Repeat("x", 80) + "foo"}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.views[preview] = a.previewView
	a.bindings = a.defaultBindings()
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(40, 8)
	a.previewView.SetRect(0, 0, 40, 8)
	a.setFilter(preview, "foo")
	draw := func() { a.previewView.Draw(screen); a.drawTextSelection(screen) }
	press := func(ch rune) { a.keys(tcell.NewEventKey(tcell.KeyRune, ch, 0)); draw() }
	check := func(x, y int, active bool) {
		t.Helper()
		_, _, style, _ := screen.GetContent(x, y)
		_, bg, attrs := style.Decompose()
		if active && bg != uiColors["search"] || !active && attrs&tcell.AttrUnderline == 0 {
			t.Fatalf("match at %d,%d active=%t: %v", x, y, active, style)
		}
	}
	draw()
	if len(a.matches[preview]) != 4 {
		t.Fatalf("matches: %+v", a.matches[preview])
	}
	check(1, 1, true)
	check(5, 1, false)
	press('n')
	check(1, 1, false)
	check(5, 1, true)
	press('n')
	check(9, 2, true)
	press('n')
	_, column := a.previewView.GetScrollOffset()
	check(81-column, 3, true)
	press('n')
	check(1, 1, true)
	press('N')
	if a.textMatch[preview] != 3 {
		t.Fatal("previous match did not wrap")
	}
	a.keys(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	draw()
	_, _, style, _ := screen.GetContent(1, 1)
	fg, bg, attrs := style.Decompose()
	if fg != tcell.ColorRed || bg == uiColors["search"] || attrs&tcell.AttrUnderline != 0 || len(a.matches[preview]) != 0 || a.previewView.GetText(false) != a.previewText {
		t.Fatal("Esc did not restore original styled text")
	}
}

func TestTextPaneVisibleCursor(t *testing.T) {
	for _, p := range []pane{preview, status, history} {
		t.Run(paneNames[p], func(t *testing.T) {
			a := &app{focus: p, footer: textView()}
			for i := range a.views {
				a.views[i] = listView(false)
			}
			view := textView().SetDynamicColors(true).SetText("one\n[red]two[-]\nthree\nfour\nfive\nsix\nseven")
			view.SetBorder(true)
			view.SetRect(0, 0, 30, 5)
			a.views[p] = view
			if p == history {
				a.evolutionLog = nativeLog{active: true, view: view}
			}
			a.bindings = a.defaultBindings()
			var copied string
			a.clipboard = func(text string) error { copied = text; return nil }
			screen := tcell.NewSimulationScreen("")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(40, 10)
			press := func(key tcell.Key, r rune, mod tcell.ModMask) {
				t.Helper()
				if a.keys(tcell.NewEventKey(key, r, mod)) != nil {
					t.Fatalf("unhandled key %v %q", key, r)
				}
			}
			assertCursor := func(line, row int) {
				t.Helper()
				view.Draw(screen)
				a.drawTextSelection(screen)
				_, _, style, _ := screen.GetContent(1, row)
				_, bg, attrs := style.Decompose()
				if a.textSelection[p].cursor != line || bg != tcell.PaletteColor(238) || attrs&tcell.AttrReverse != 0 {
					t.Fatalf("cursor = %d, style = %v; want line %d", a.textSelection[p].cursor, style, line)
				}
			}
			assertCursor(0, 1)
			press(tcell.KeyRune, 'j', 0)
			assertCursor(1, 2)
			_, _, style, _ := screen.GetContent(1, 2)
			fg, _, _ := style.Decompose()
			if fg != tcell.ColorRed {
				t.Fatal("cursor replaced foreground color")
			}
			press(tcell.KeyRune, 'y', 0)
			if copied != "two" {
				t.Fatalf("cursor line copy = %q", copied)
			}
			press(tcell.KeyDown, 0, 0)
			press(tcell.KeyDown, 0, tcell.ModShift)
			press(tcell.KeyRune, 'y', 0)
			if copied != "three\nfour" {
				t.Fatalf("selection did not start at cursor: %q", copied)
			}
			assertCursor(3, 3)
			press(tcell.KeyEsc, 0, 0)
			assertCursor(3, 3)
			press(tcell.KeyDown, 0, tcell.ModShift)
			press(tcell.KeyRune, 'y', 0)
			if copied != "four\nfive" {
				t.Fatalf("Esc lost cursor: %q", copied)
			}
			press(tcell.KeyEnd, 0, 0)
			assertCursor(6, 3)
			press(tcell.KeyHome, 0, 0)
			assertCursor(0, 1)
			press(tcell.KeyPgDn, 0, 0)
			assertCursor(3, 3)
			press(tcell.KeyRune, ',', 0)
			assertCursor(0, 1)
		})
	}
}

func TestShiftTabPaneCycling(t *testing.T) {
	a := &app{
		screen: tview.NewApplication(), footer: textView(), previewView: textView(), statusView: textView(),
		body: tview.NewFlex(), left: tview.NewFlex(), right: tview.NewFlex(),
		refs: listView(false), log: revisionListView(), journal: listView(false),
	}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
	a.bindings = a.defaultBindings()

	// Test forward cycling with Tab
	a.setFocus(changes)
	if a.keys(tcell.NewEventKey(tcell.KeyTAB, 0, 0)) != nil {
		t.Fatal("Tab key not handled")
	}
	if a.focus != history {
		t.Fatalf("Tab did not advance to history, got %v", a.focus)
	}

	// Test backward cycling with Shift+Tab
	if a.keys(tcell.NewEventKey(tcell.KeyBacktab, 0, 0)) != nil {
		t.Fatal("Shift+Tab key not handled")
	}
	if a.focus != changes {
		t.Fatalf("Shift+Tab did not go back to changes, got %v", a.focus)
	}

	// Test wrap around backward
	a.setFocus(preview)
	if a.keys(tcell.NewEventKey(tcell.KeyBacktab, 0, 0)) != nil {
		t.Fatal("Shift+Tab from preview not handled")
	}
	if a.focus != history {
		t.Fatalf("Shift+Tab from preview did not wrap to history, got %v", a.focus)
	}
}
