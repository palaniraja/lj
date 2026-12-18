package ui

import (
	"strings"
	"testing"

	"lj/internal/config"
	"lj/internal/jj"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestSuggestedInputSelectionColor(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView()}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.suggestedInput("Filter by Path", "", []string{"first.go", "second.go"}, func(string) {})
	field := a.input.(*tview.InputField)
	field.InputHandler()(tcell.NewEventKey(tcell.KeyTab, 0, 0), nil)
	list, ok := a.screen.GetFocus().(*styledList)
	if !ok {
		t.Fatal("Tab did not focus suggestions")
	}
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	list.SetRect(0, 0, 30, 5)
	for _, row := range []int{0, 1} {
		list.SetCurrentItem(row)
		list.Draw(screen)
		for x := 1; x < 29; x++ {
			_, _, style, _ := screen.GetContent(x, row+1)
			fg, bg, attrs := style.Decompose()
			if fg != tcell.ColorDefault || bg != tcell.PaletteColor(238) || attrs&(tcell.AttrBold|tcell.AttrReverse) != 0 {
				t.Fatalf("suggestion cell (%d,%d) has unclear selection: %v", x, row+1, style)
			}
		}
	}
}

func TestSuggestedInputAppliesMatchingPath(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView()}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	got := ""
	a.suggestedInput("Filter by Path", "intertest", []string{"internal/ui/views_test.go", "README.md"}, func(value string) { got = value })
	field := a.input.(*tview.InputField)
	field.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	if got != "internal/ui/views_test.go" || a.input != nil {
		t.Fatalf("Enter applied %q, want the full suggested path", got)
	}
}

func TestCustomCommandInputs(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: changes, source: changes, log: revisionListView()}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.views[changes] = a.log
	a.snapshot.Changes = []jj.Change{{ID: "full-working-id", Change: "working-change", Working: true}, {ID: "older-id", Change: "older-change"}}
	a.snapshot.Bookmarks = []jj.Ref{{Name: "local/provisioning", Target: "older-id"}, {Name: "remote", Remote: "origin", Target: "older-id"}, {Name: "conflicted", Conflict: true, Target: "older-id"}}
	c := config.Command{Label: "Restore", Scope: "global", Mode: "capture", Argv: []string{"jj", "restore", "--from", "{from}", "--into", "{to}"}, Inputs: []config.CommandInput{{Name: "from", Title: "From bookmark", Type: "bookmark"}, {Name: "to", Title: "To revision", Type: "revision"}}}
	a.commands = []config.Command{c}
	a.customMenu()
	if len(a.modal.shown) != 1 {
		t.Fatal("input command missing from Custom Commands")
	}
	selectRow := func(row int) {
		t.Helper()
		a.modal.view.SetCurrentItem(row)
		a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	}
	selectRow(0)
	if a.modal.title != "From bookmark" || a.modal.overlayHeight == 0 || len(a.modal.shown) != 1 || a.modal.shown[0].title != "local/provisioning" {
		t.Fatal("bookmark input must show only unconflicted local bookmarks")
	}
	a.modal.query = "provision"
	a.renderMenu()
	selectRow(0)
	if a.modal.title != "To revision" || a.modal.overlayHeight == 0 || a.modal.targetPick == nil {
		t.Fatal("revision input must reuse searchable, loadable target picker")
	}
	selectRow(0)
	if a.modal.title != "Run Restore?" || a.modal.view.GetCurrentItem() != 0 || !strings.Contains(a.modal.rows[2].title, "jj restore --from local/provisioning --into full-working-id") {
		t.Fatalf("incorrect final confirmation: %+v", a.modal)
	}
	selectRow(0)
	if a.modal != nil || a.busy || len(a.entries) != 0 {
		t.Fatal("Cancel executed the command")
	}
	a.custom(c)
	a.keys(tcell.NewEventKey(tcell.KeyEscape, 0, 0))
	if a.modal != nil || a.busy {
		t.Fatal("Esc must cancel input flow")
	}
}

func TestOverlayInputColors(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView()}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(100, 24)
	for _, multiline := range []bool{false, true} {
		if multiline {
			a.descriptionInput("Commit", "Marked files: 3", "sample", func(string) {})
		} else {
			a.openInput("Bookmark", "Name", "sample", func(string) {}, "Choose a name")
		}
		a.pages.SetRect(0, 0, 100, 24)
		a.pages.Draw(screen)
		var x, y int
		switch field := a.input.(type) {
		case *tview.TextArea:
			x, y, _, _ = field.GetInnerRect()
		case *tview.InputField:
			x, y, _, _ = field.GetInnerRect()
		}
		_, _, inputStyle, _ := screen.GetContent(x, y)
		inputFG, bg, _ := inputStyle.Decompose()
		if inputFG != tcell.ColorDefault {
			t.Fatalf("multiline=%v input foreground=%v", multiline, inputFG)
		}
		if bg != tcell.ColorDefault {
			t.Fatalf("multiline=%v input background=%v", multiline, bg)
		}
		_, _, labelStyle, _ := screen.GetContent(x, y-1)
		fg, _, _ := labelStyle.Decompose()
		if fg != tcell.ColorGray {
			t.Fatalf("multiline=%v label foreground=%v", multiline, fg)
		}
		a.closeInput()
	}
}
