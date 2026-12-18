package ui

import (
	"slices"
	"strings"
	"testing"

	"lj/internal/config"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestHelpColumns(t *testing.T) {
	view := listView(false)
	fillMenuList(view, []item{{title: "S  Squash"}, {title: "Ctrl+R  Refresh"}, {title: "Global", heading: true}}, "", true)
	for i, want := range []string{"               S  Squash", "          Ctrl+R  Refresh", "               ── Global ──"} {
		got, _ := view.GetItemText(i)
		if tview.NewTextView().SetDynamicColors(true).SetText(got).GetText(true) != want {
			t.Errorf("row %d = %q, want %q", i, got, want)
		}
	}
}

func TestHelpSearch(t *testing.T) {
	for _, tc := range []struct {
		title, query string
		want         bool
	}{
		{"S  Squash into parent", "s", false},
		{"S  Squash into parent", "S", true},
		{"s  Split working copy", "key:S", false},
		{"S  Squash into parent", "squash", true},
		{"Ctrl+R  Refresh workspace", "key:ctrl+r", true},
		{"/  Search", "/", true},
		{"?  Help", "key:?", true},
		{"S  Squash into parent", "@S", true},
		{"s  Split working copy", "@S", false},
		{"S  Squash into parent", "@squash", false},
		{"Ctrl+R  Refresh workspace", "@ctrl+r", true},
	} {
		if got := helpMatch(item{title: tc.title}, tc.query); got != tc.want {
			t.Errorf("helpMatch(%q, %q) = %t, want %t", tc.title, tc.query, got, tc.want)
		}
	}
}

func TestHelpGroupsAndScopeToggle(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: changes, source: changes, log: revisionListView(), refs: listView(false)}
	for i := range a.views {
		a.views[i] = listView(false)
	}
	a.bindings = a.defaultBindings()
	a.loadCommands([]config.Command{
		{Label: "External diff", Scope: "changes", Key: "V", Mode: "terminal", Argv: []string{"diff-tool"}},
		{Label: "Menu tool", Scope: "global", Argv: []string{"tool"}},
	})
	a.help()
	headings := func() []string {
		var names []string
		for _, row := range a.modal.shown {
			if row.heading && row.title != "" {
				names = append(names, row.title)
			}
		}
		return names
	}
	want := []string{"Global", "External / Custom Commands", "Status", "Files", "Workspaces", "Bookmarks / Remotes / Tags", "Bookmark History", "Changes", "Operation Log", "Command Log", "Evolution", "Preview", "Revision Files"}
	if !a.modal.helpAll || !slices.Equal(headings(), want) {
		t.Fatalf("help sections: %v", headings())
	}
	customCount := 0
	for _, row := range a.modal.shown {
		if strings.Contains(row.title, "External diff") {
			customCount++
		}
	}
	if customCount != 1 {
		t.Fatalf("custom command repeated %d times", customCount)
	}
	a.keys(tcell.NewEventKey(tcell.KeyRune, 'a', 0))
	if a.modal.helpAll || !slices.Equal(headings(), []string{"Global", "External / Custom Commands", "Changes"}) {
		t.Fatalf("current-pane help: %v", headings())
	}
	a.modal.query = "@D"
	a.fillHelp()
	if !slices.Contains(headings(), "Workspaces") {
		t.Fatal("search did not include other tabs")
	}
	for _, row := range a.modal.shown {
		if !row.heading && !strings.HasPrefix(row.title, "D  ") {
			t.Fatalf("key search included unrelated row: %q", row.title)
		}
	}
	a.modal.query = "no-such-keybinding"
	a.fillHelp()
	if len(a.modal.shown) != 0 || len(headings()) != 0 {
		t.Fatal("empty search retained empty section headers")
	}
}

func TestHelpRunsApplicableCommands(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: changes}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	called := ""
	a.bindings = []binding{
		{"G", "Global action", global, func() { called = "global" }},
		{"r", "Current action", changes, func() { called = "current" }},
		{"r", "Other action", bookmarks, func() { called = "other" }},
		{"?", "Help", global, a.help},
	}
	selectRow := func(title string) {
		t.Helper()
		for i, row := range a.modal.shown {
			if row.title == title {
				a.modal.view.SetCurrentItem(i)
				a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
				return
			}
		}
		t.Fatalf("missing help row %q", title)
	}
	a.help()
	selectRow("r  Other action")
	selectRow("j/k/↑/↓  Navigate")
	selectRow("?  Help")
	if called != "" || a.modal == nil {
		t.Fatal("inactive or excluded help row executed")
	}
	selectRow("r  Current action")
	if called != "current" || a.modal != nil {
		t.Fatal("current-pane help action did not execute and close Help")
	}
	a.help()
	selectRow("G  Global action")
	if called != "global" || a.modal != nil {
		t.Fatal("global help action did not execute")
	}
}
