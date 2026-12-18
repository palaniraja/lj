package ui

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"lj/internal/jj"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestTagsMergeMatchingRemoteRows(t *testing.T) {
	a := &app{tab: 2, refs: listView(false), snapshot: jj.Snapshot{Tags: []jj.Ref{
		{Name: "v2", Remote: "origin", Target: "abcd", Tracked: true},
		{Name: "v2", Target: "abcd"},
		{Name: "v2", Remote: "other", Target: "efab"},
		{Name: "v1", Remote: "origin", Target: "efab"},
	}}}
	a.renderRefs()
	if got := a.refs.GetItemCount(); got != 3 {
		t.Fatalf("got %d rows, want 3", got)
	}
	label, _ := a.refs.GetItemText(0)
	if !strings.Contains(label, "v2 @origin [yellow::d]"+tview.Escape("[tracked]")+"[-::-]") || a.ref().Remote != "" {
		t.Fatalf("expected a local tag with its remote on the same row: %q, %+v", label, a.ref())
	}
	a.filters[bookmarks] = "v2@origin"
	a.renderRefs()
	if len(a.refsShown) != 1 || a.ref().Remote != "" {
		t.Fatalf("filter did not find the merged tag: %+v", a.refsShown)
	}
}

func TestRemotePickerUsesCenteredOverlay(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: bookmarks}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.snapshot.Remotes = []string{"other", "origin"}
	var chosen string
	a.chooseRemote("Push to which remote?", false, func(remote string) { chosen = remote })
	_, body := a.pages.GetFrontPage()
	if _, ok := body.(*tview.Flex); !ok || a.modal.overlayHeight != 4 {
		t.Fatalf("expected compact overlay, got %T with height %d", body, a.modal.overlayHeight)
	}
	a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), nil)
	if chosen != "origin" || a.modal != nil || a.screen.GetFocus() != a.view(bookmarks) {
		t.Fatal("remote selection did not close the overlay and restore pane focus")
	}
}

func TestRemoteManagement(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: bookmarks, tab: 1}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.snapshot.Remotes = []string{"other", "origin"}
	a.snapshot.RemoteURLs = map[string]string{"origin": "https://example.invalid/repo.git"}
	a.filterRemote()
	if !a.modal.manageRemotes || len(a.modal.shown) != 3 {
		t.Fatal("remote manager must include all configured remotes")
	}
	a.keys(tcell.NewEventKey(tcell.KeyRune, 'e', 0))
	if a.input != nil || !strings.Contains(a.message, "Select a configured remote") {
		t.Fatal("All remotes pseudo-row must not be editable")
	}
	a.modal.view.SetCurrentItem(1)
	a.loadingPreview = true
	a.keys(tcell.NewEventKey(tcell.KeyRune, 'e', 0))
	a.modal.view.SetCurrentItem(2)
	a.loadingPreview = false
	a.runPendingAction()
	if a.input != nil {
		t.Fatal("queued edit must not follow a changed remote selection")
	}
	a.modal.view.SetCurrentItem(1)
	a.keys(tcell.NewEventKey(tcell.KeyRune, 'e', 0))
	name := a.input.(*tview.InputField)
	if name.GetText() != "origin" {
		t.Fatal("edit form name not populated")
	}
	name.InputHandler()(tcell.NewEventKey(tcell.KeyTab, 0, 0), nil)
	url := a.input.(*tview.InputField)
	if url.GetText() != a.snapshot.RemoteURLs["origin"] {
		t.Fatal("edit form URL not populated")
	}
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(100, 24)
	a.pages.SetRect(0, 0, 100, 24)
	a.pages.Draw(screen)
	var rendered strings.Builder
	for y := 0; y < 24; y++ {
		for x := 0; x < 100; x++ {
			ch, _, _, _ := screen.GetContent(x, y)
			rendered.WriteRune(ch)
		}
	}
	for _, want := range []string{"Name:", "URL:", "origin", "https://example.invalid/repo.git"} {
		if !strings.Contains(rendered.String(), want) {
			t.Fatalf("form does not render %q", want)
		}
	}
	url.InputHandler()(tcell.NewEventKey(tcell.KeyEsc, 0, 0), nil)
	if a.input != nil || a.screen.GetFocus() != a.modal.view {
		t.Fatal("cancel must return to remote picker")
	}
	a.keys(tcell.NewEventKey(tcell.KeyRune, 'd', 0))
	if a.modal.title != "Delete remote origin?" || a.modal.view.GetCurrentItem() != 0 || a.modal.rows[0].title != "Cancel" || a.busy {
		t.Fatal("delete must ask for confirmation and default to Cancel")
	}
	a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	if a.busy || a.modal != nil {
		t.Fatal("cancel must not delete a remote")
	}
	a.filterRemote()
	a.keys(tcell.NewEventKey(tcell.KeyRune, 'n', 0))
	name = a.input.(*tview.InputField)
	if name.GetText() != "" {
		t.Fatal("new remote name must be empty")
	}
	name.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	if a.input == nil || a.busy || !strings.Contains(a.message, "required") {
		t.Fatal("empty remote fields must not submit")
	}
	name.InputHandler()(tcell.NewEventKey(tcell.KeyEsc, 0, 0), nil)
	var gotName, gotURL string
	a.remoteForm("Add remote", "upstream", "https://example.invalid/upstream.git", func(name, url string) { gotName, gotURL = name, url })
	a.input.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	if gotName != "upstream" || gotURL != "https://example.invalid/upstream.git" || a.input != nil {
		t.Fatal("two-field submission did not apply both values")
	}
	a.closeMenu()
	a.snapshot.Remotes = nil
	a.filterRemote()
	a.keys(tcell.NewEventKey(tcell.KeyRune, 'n', 0))
	if a.input == nil {
		t.Fatal("must allow adding the first remote")
	}
	a.closeInput()
	a.closeMenu()
	a.chooseRemote("Fetch remote", false, func(string) {})
	if a.modal != nil {
		t.Fatal("empty fetch picker must not open")
	}
	a.snapshot.Remotes = []string{"origin"}
	a.chooseRemote("Fetch remote", false, func(string) {})
	if a.modal.manageRemotes {
		t.Fatal("remote management keys must not leak into fetch picker")
	}
}

func TestRemoteClipboard(t *testing.T) {
	t.Setenv("SSH_CONNECTION", "test")
	t.Setenv("TMUX", "")
	args, err := clipboardCommand("linux", os.Getenv, exec.LookPath)
	if err == nil || args != nil {
		t.Fatal("SSH must use the terminal, not a remote desktop clipboard")
	}
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	if err := writeClipboard(screen, "remote text"); err != errClipboardRequest {
		t.Fatalf("terminal fallback: %v", err)
	}
	if string(screen.GetClipboardData()) != "remote text" {
		t.Fatal("terminal did not receive clipboard request")
	}
	t.Setenv("TMUX", "test")
	args, err = clipboardCommand("linux", os.Getenv, func(name string) (string, error) { return name, nil })
	if err != nil || !slices.Equal(args, []string{"tmux", "load-buffer", "-w", "-"}) {
		t.Fatalf("tmux command = %v, error = %v", args, err)
	}
}
