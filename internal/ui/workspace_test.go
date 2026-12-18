package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lj/internal/jj"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestWorkspaceTabs(t *testing.T) {
	for _, narrow := range []bool{false, true} {
		a := &app{
			screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), previewView: textView(), statusView: textView(),
			body: tview.NewFlex(), left: tview.NewFlex(), right: tview.NewFlex(),
			refs: listView(false), log: revisionListView(), journal: listView(false), busy: true, narrow: narrow,
		}
		a.workingFiles = a.newFileBrowser(files, "No files")
		a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
		a.bindings = a.defaultBindings()
		a.snapshot.Workspaces = []jj.Workspace{
			{Name: "default", Root: "/fixture/default", ID: "first", Current: true},
			{Name: "feature[red]", Root: "/fixture/feature", ID: "second", Change: "change"},
		}
		a.workingFiles.query = "file"
		a.setFocus(files)
		if a.keys(tcell.NewEventKey(tcell.KeyRune, ']', 0)) != nil || a.bindingScope() != workspaceBrowser || a.screen.GetFocus() != a.workspaceList || a.browser(files) != nil {
			t.Fatal("Workspaces tab did not replace Files and its action scope")
		}
		var visible tview.Primitive
		if narrow {
			visible = a.body.GetItem(0)
		} else {
			visible = a.left.GetItem(1)
		}
		if visible != a.workspaceList || !strings.Contains(a.workspaceList.GetTitle(), "[green]Workspaces") {
			t.Fatal("workspace list or tab title not displayed")
		}
		a.forgetWorkspace()
		if a.modal != nil || !strings.Contains(a.message, "Switch to another") {
			t.Fatal("allowed forgetting the active workspace")
		}
		a.keys(tcell.NewEventKey(tcell.KeyRune, 'D', 0))
		if a.modal != nil || !strings.Contains(a.message, "Switch to another") {
			t.Fatal("allowed deleting the active workspace")
		}
		a.workspaceList.SetCurrentItem(1)
		if a.selectedRevision().ID != "second" || !strings.Contains(a.previewText, "second") {
			t.Fatalf("workspace selection did not update Preview: revision=%+v source=%v preview=%q", a.selectedRevision(), a.source, a.previewText)
		}
		a.setFilter(files, "feature")
		if len(a.workspacesShown) != 1 || a.workspace().Name != "feature[red]" || a.workingFiles.query != "file" {
			t.Fatal("workspace filtering changed file state or lost selection mapping")
		}
		for _, key := range []rune{'c', 's'} {
			if a.keys(tcell.NewEventKey(tcell.KeyRune, key, 0)) == nil {
				t.Fatalf("workspace tab consumed file action %q", key)
			}
		}
		if a.keys(tcell.NewEventKey(tcell.KeyRune, ' ', 0)) != nil || !strings.Contains(a.blockedMessage, "Not queued: Switch workspace") {
			t.Fatal("Space did not invoke workspace switching")
		}
		if a.keys(tcell.NewEventKey(tcell.KeyEnter, 0, 0)) == nil {
			t.Fatal("Enter still invokes workspace switching")
		}
		if !strings.Contains(a.footerText(), "Switch: [aqua]<space>[-]") {
			t.Fatal("workspace footer does not show Space")
		}
		a.forgetWorkspace()
		if a.modal == nil || !strings.Contains(a.modal.rows[2].title, "remain on disk") {
			t.Fatal("forget lacks non-destructive confirmation")
		}
		a.closeMenu()
		if a.keys(tcell.NewEventKey(tcell.KeyRune, 'D', 0)) != nil || a.modal == nil {
			t.Fatal("D did not open deletion confirmation")
		}
		if a.modal.title != "Delete workspace and files?" || !strings.Contains(a.modal.rows[2].title, "/fixture/feature") || !strings.Contains(a.modal.rows[2].title, "delete its directory") || a.modal.view.GetCurrentItem() != 0 {
			t.Fatal("deletion confirmation lacks path, warning, or default cancel")
		}
		a.closeMenu()
		if len(a.snapshot.Workspaces) != 2 {
			t.Fatal("cancel changed workspaces")
		}
		a.workspacesShown[0].Root = ""
		a.removeWorkspace(true)
		if a.modal != nil || !strings.Contains(a.message, "cannot delete safely") {
			t.Fatal("allowed deletion without a recorded path")
		}
		if a.keys(tcell.NewEventKey(tcell.KeyRune, '[', 0)) != nil || a.view(files) != a.workingFiles.list || a.workingFiles.query != "file" {
			t.Fatal("Files tab did not restore its original state")
		}
		a.switchFilesTab()
		a.setFilter(files, "")
		a.workspaceList.SetCurrentItem(1)
		selected := a.workspace().Name
		for _, target := range []rune{'1', '3', '4', '5', '0'} {
			a.keys(tcell.NewEventKey(tcell.KeyRune, target, 0))
			a.keys(tcell.NewEventKey(tcell.KeyRune, '2', 0))
			if !a.workspacesActive || a.bindingScope() != workspaceBrowser || a.screen.GetFocus() != a.workspaceList || a.workspace().Name != selected {
				t.Fatalf("returning from pane %c reset workspace tab or selection", target)
			}
		}
		a.openWorkingFiles()
		if a.workspacesActive || a.bindingScope() != files {
			t.Fatal("working-copy shortcut did not restore Files")
		}
	}
}

func TestStaleWorkspaceStatusWarning(t *testing.T) {
	a := &app{statusView: textView().SetDynamicColors(true), snapshot: jj.Snapshot{Stale: true}}
	a.renderText(status)
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(60, 4)
	a.statusView.SetRect(0, 0, 60, 4)
	a.statusView.Draw(screen)
	for _, tc := range []struct {
		x, y int
		fg   tcell.Color
	}{{0, 0, tcell.ColorYellow}, {6, 1, tcell.ColorAqua}} {
		_, _, style, _ := screen.GetContent(tc.x, tc.y)
		fg, _, attrs := style.Decompose()
		if fg != tc.fg || attrs&tcell.AttrBold == 0 {
			t.Fatalf("stale warning cell (%d,%d): %v", tc.x, tc.y, style)
		}
	}
	a.snapshot.Stale = false
	a.statusText = "No changes"
	a.renderText(status)
	if a.statusView.GetText(true) != "No changes" {
		t.Fatal("stale warning persisted after recovery")
	}
}

func TestUpdateStaleWorkspaceConfirmation(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), runner: jj.Runner{Root: "/fixture/current"}}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.bindings = a.defaultBindings()
	a.workspaceList = listView(false)
	a.snapshot = jj.Snapshot{Stale: true, Workspaces: []jj.Workspace{{Name: "current", Root: a.runner.Root, Current: true}}}
	a.renderWorkspaces()
	if label, _ := a.workspaceList.GetItemText(0); !strings.Contains(label, "(stale)") {
		t.Fatal("stale workspace is not identified in the list")
	}
	for _, selected := range []bool{false, true} {
		a.focus, a.workspacesActive = files, selected
		want := "/fixture/current"
		if selected {
			want = "/fixture/selected"
			a.workspaceList = listView(false)
			a.workspaceList.AddItem("selected", "", 0, nil)
			a.workspacesShown = []jj.Workspace{{Name: "selected", Root: want}}
		}
		if a.keys(tcell.NewEventKey(tcell.KeyRune, 'U', 0)) != nil || a.modal == nil {
			t.Fatal("Shift+U did not open recovery confirmation")
		}
		if a.modal.title != "Update Stale Workspace" || a.modal.view.GetCurrentItem() != 0 {
			t.Fatal("recovery must use shared confirmation defaulting to Cancel")
		}
		var text strings.Builder
		for _, row := range a.modal.rows {
			text.WriteString(row.title)
		}
		if !strings.Contains(text.String(), want) || !strings.Contains(text.String(), "may report conflicts") {
			t.Fatalf("confirmation missing target or warning: %s", text.String())
		}
		a.closeMenu()
		if a.busy {
			t.Fatal("cancel started recovery")
		}
	}
}

func TestWorkspaceDirectoryOption(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), workspacesActive: true, workspaceList: listView(false)}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.workspacesShown = []jj.Workspace{{Name: "feature", Root: "/fixture/feature"}}
	a.workspaceList.AddItem("feature", "", 0, nil)
	a.switchWorkspace()
	if a.modal == nil || a.modal.view.GetCurrentItem() != 0 {
		t.Fatal("workspace overlay must default to Cancel")
	}
	pick := a.modal.rows[2].pick
	a.closeMenu()
	pick()
	if a.modal == nil || a.modal.title != "Enable Shell Integration" || a.quitting || a.busy {
		t.Fatal("missing shell integration must show setup without switching or quitting")
	}
	var text strings.Builder
	for _, row := range a.modal.rows {
		text.WriteString(row.title)
	}
	if !strings.Contains(text.String(), "lj --shell-integration") {
		t.Fatal("shell setup command missing")
	}
}

func TestSwitchWorkspace(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "jj.toml"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	if err := os.WriteFile(filepath.Join(dir, "jj.toml"), []byte("[user]\nname = 'Test Author'\nemail = 'test@example.invalid'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("jj", "git", "init", filepath.Join(dir, "main"))
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("init: %v: %s", err, out)
	}
	runner, err := jj.Open(filepath.Join(dir, "main"))
	if err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(dir, "feature")
	if result := runner.JJ(false, false, "workspace", "add", "--", destination); result.Err != nil {
		t.Fatal(result.Stderr)
	}
	destination, err = filepath.EvalSymlinks(destination)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	screen := tcell.NewSimulationScreen("")
	a := &app{
		screen: tview.NewApplication().SetScreen(screen), pages: tview.NewPages(), footer: textView(), previewView: textView(), statusView: textView(),
		body: tview.NewFlex(), left: tview.NewFlex(), right: tview.NewFlex(),
		refs: listView(false), log: revisionListView(), journal: listView(false), runner: runner, snapshot: snapshot, busy: true,
		markedChanges: map[string]bool{"old": true}, commitDraft: "Keep this draft",
	}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
	a.switchFilesTab()
	for i, w := range a.workspacesShown {
		if !w.Current {
			a.workspaceList.SetCurrentItem(i)
		}
	}
	a.screen.SetRoot(a.body, true)
	finished := make(chan struct{})
	var runErr error
	go func() {
		runErr = a.screen.Run()
		close(finished)
	}()
	defer func() {
		a.screen.Stop()
		<-finished
		if runErr != nil {
			t.Error(runErr)
		}
	}()
	a.screen.QueueUpdateDraw(func() {
		a.busy = false
		a.switchWorkspace()
		if a.modal == nil || a.modal.title != "Switch Workspace" || a.modal.view.GetCurrentItem() != 0 {
			t.Error("workspace switch must open an overlay with Cancel selected")
			return
		}
		if a.modal.rows[2].title != "Switch to Workspace Directory" {
			t.Error("workspace directory action missing")
		}
		open := a.modal.rows[1].pick
		a.closeMenu()
		open()
	})
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		done := false
		a.screen.QueueUpdateDraw(func() {
			if a.busy || a.working {
				return
			}
			done = true
			if a.runner.Root != destination || a.selectedRevision().ID == "" || len(a.markedChanges) != 0 || a.commitDraft != "Keep this draft" {
				t.Errorf("switch state: root=%q message=%q marks=%v draft=%q", a.runner.Root, a.message, a.markedChanges, a.commitDraft)
			}
			if a.screen.GetFocus() != a.workspaceList || a.workspace().Name != "feature" || !a.workspace().Current {
				t.Error("switch lost focused workspace or current marker")
			}
		})
		if done {
			leftFor := ""
			a.screen.QueueUpdateDraw(func() {
				a.leaveWorkspace = func(path string) { leftFor = path }
				for _, w := range a.snapshot.Workspaces {
					if !w.Current {
						a.openWorkspace(w, true)
						break
					}
				}
			})
			select {
			case <-finished:
				if leftFor != runner.Root || a.runner.Root != destination {
					t.Fatalf("directory exit: target=%q original=%q view=%q", leftFor, runner.Root, a.runner.Root)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("directory-switch exit timed out")
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("workspace switch timed out")
}
