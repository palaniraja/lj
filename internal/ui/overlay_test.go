package ui

import (
	"strings"
	"testing"

	"lj/internal/config"
	"lj/internal/jj"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestTugUsesCenteredOverlays(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: bookmarks}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.refs = a.views[bookmarks].(*styledList)
	a.refsShown = []jj.Ref{{Name: "example", Target: "abc123"}}
	a.snapshot.Changes = []jj.Change{
		{ID: "def456", Change: "qpst", Working: true, Parents: []string{"def789"}},
		{ID: "def789", Change: "uvwx"},
	}
	assertOverlay := func(title string) {
		t.Helper()
		_, body := a.pages.GetFrontPage()
		if _, ok := body.(*tview.Flex); !ok || a.modal == nil || !strings.HasPrefix(a.modal.title, title) {
			t.Fatalf("expected centered %q overlay, got %T", title, body)
		}
	}
	selectRow := func(row int) {
		a.modal.view.SetCurrentItem(row)
		a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), nil)
	}
	a.tug()
	assertOverlay("Tug example")
	selectRow(0)
	assertOverlay("Tug example?")
	a.closeMenu()
	a.tug()
	selectRow(1)
	assertOverlay("Tug target")
	selectRow(1)
	assertOverlay("Tug example?")
	a.closeMenu()
	a.snapshot.Changes[0].Parents = []string{"def789", "abc123"}
	a.tug()
	assertOverlay("Pick tug target")
	a.closeMenu()
	if a.screen.GetFocus() != a.refs {
		t.Fatal("closing Tug did not restore bookmark focus")
	}
}

func TestOutputUsesFullWidth(t *testing.T) {
	if rows := wrapMenuMessages(outputRows("12345 6789"), 10); len(rows) != 1 {
		t.Fatal("output wrapped before the right edge")
	}
}

func TestOverlayMessagesWrapOnResize(t *testing.T) {
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView()}
	for i := range a.views {
		a.views[i] = listView(false)
	}
	message := "Delete the directory /fixture/a-very-long-workspace-directory-name and all its contents. This warning must remain visible through the final word: END."
	confirmed := false
	a.confirm("Delete workspace?", message, func() { confirmed = true })
	for _, width := range []int{100, 48, 72} {
		screen.SetSize(width, 30)
		a.pages.SetRect(0, 0, width, 30)
		a.pages.Draw(screen)
		if a.modal.view.GetItemCount() <= 3 {
			t.Fatal("long message was not wrapped")
		}
		var text strings.Builder
		for y := 0; y < 30; y++ {
			for x := 0; x < width; x++ {
				ch, _, _, _ := screen.GetContent(x, y)
				text.WriteRune(ch)
			}
		}
		if !strings.Contains(text.String(), "END.") {
			t.Fatalf("width %d clipped the end of the warning", width)
		}
		if confirmed || a.modal.view.GetCurrentItem() != 0 || a.modal.shown[0].title != "Cancel" || a.modal.shown[1].pick == nil {
			t.Fatal("wrapping changed confirmation actions or default selection")
		}
	}
	field := tview.NewInputField()
	form := inputForm("Input", message, field)
	overlay := centeredOverlay(form, 5, 0)
	overlay.SetRect(0, 0, 48, 30)
	screen.Clear()
	overlay.Draw(screen)
	_, _, _, metadataHeight := form.GetItem(0).GetRect()
	if metadataHeight < 4 {
		t.Fatal("input metadata did not grow to fit wrapped message")
	}
}

func TestCustomCommandsOverlayAndOutput(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: changes, source: changes, log: revisionListView(), refs: listView(false)}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.commands = []config.Command{{Label: "Delta", Scope: "global", Mode: "terminal", Argv: []string{"delta"}}, {Label: "Log", Scope: "global", Mode: "output", Argv: []string{"jj", "log"}}}
	a.customMenu()
	if a.modal == nil || a.modal.title != "Custom Commands" || a.modal.overlayHeight == 0 || len(a.modal.rows) != 2 {
		t.Fatal("custom commands did not use compact titled picker")
	}
	if a.modal.view.secondary || a.modal.rows[0].markup != "Delta [gray](terminal)[-]" || a.modal.rows[1].markup != "Log [gray](output)[-]" {
		t.Fatal("picker should show command mode inline in gray parentheses")
	}
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	for _, width := range []int{100, 48} {
		screen.SetSize(width, 24)
		a.pages.SetRect(0, 0, width, 24)
		a.pages.Draw(screen)
		_, _, _, height := a.modal.view.GetRect()
		if height != 4 {
			t.Fatalf("two single-line commands need height 4, got %d", height)
		}
		var visible strings.Builder
		for y := 0; y < 24; y++ {
			for x := 0; x < width; x++ {
				ch, _, _, _ := screen.GetContent(x, y)
				visible.WriteRune(ch)
			}
		}
		for _, text := range []string{"Delta", "terminal", "Log", "output"} {
			if !strings.Contains(visible.String(), text) {
				t.Fatalf("custom picker clipped %q at width %d", text, width)
			}
		}
	}
	a.closeMenu()
	a.output("Log", "first\nsecond")
	if a.modal == nil || a.modal.overlayHeight != 0 || a.modal.view != a.screen.GetFocus() {
		t.Fatal("command output did not use full-screen view")
	}
}
