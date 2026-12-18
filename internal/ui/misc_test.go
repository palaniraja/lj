package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"lj/internal/config"
	"lj/internal/jj"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestRevisionBrowserNavigation(t *testing.T) {
	for _, narrow := range []bool{false, true} {
		name := "wide"
		if narrow {
			name = "narrow"
		}
		t.Run(name, func(t *testing.T) {
			a := &app{
				screen: tview.NewApplication(), footer: textView(), previewView: textView(),
				body: tview.NewFlex(), left: tview.NewFlex(), right: tview.NewFlex(),
				log: revisionListView(), statusView: textView(), refs: listView(false), journal: listView(false),
				narrow: narrow, busy: true,
			}
			working := a.newFileBrowser(files, "No working-copy changes")
			a.workingFiles = working
			a.views = [global]panel{preview: a.previewView, status: a.statusView, files: working.list, bookmarks: a.refs, changes: a.log, history: a.journal}
			a.bindings = a.defaultBindings()
			press := func(key tcell.Key, ch rune) {
				t.Helper()
				if a.keys(tcell.NewEventKey(key, ch, 0)) != nil {
					t.Fatalf("key %v %q not handled", key, ch)
				}
			}
			assertView := func(p pane, want tview.Primitive) {
				t.Helper()
				var visible tview.Primitive
				if narrow || a.zoomed {
					visible = a.body.GetItem(0)
				} else if p == files {
					visible = a.left.GetItem(1)
				} else if p == bookmarks {
					visible = a.left.GetItem(2)
				} else {
					visible = a.left.GetItem(3)
				}
				if a.focus != p || a.screen.GetFocus() != want || visible != want {
					t.Fatalf("pane %d: focus or visible widget mismatch", p)
				}
			}

			working.entries = []jj.File{{Path: "dir/one", Status: "M"}, {Path: "dir/two", Status: "A"}}
			press(tcell.KeyRune, '2')
			working.render()
			press(tcell.KeyEnter, 0)
			if len(working.rows) != 1 {
				t.Fatal("root did not collapse the tree")
			}
			press(tcell.KeyRune, ' ')
			if got := markedPaths(working.entries, working.marked); !slices.Equal(got, []string{"dir/one", "dir/two"}) {
				t.Fatalf("commit selection = %v, want all files", got)
			}
			press(tcell.KeyRune, ' ')
			if len(working.marked) != 0 {
				t.Fatal("root did not clear all marks")
			}
			a.setFilter(files, "one")
			press(tcell.KeyRune, ' ')
			if len(working.marked) != 2 {
				t.Fatal("root did not mark filtered-out files")
			}
			working.list.SetCurrentItem(2)
			assertView(files, working.list)

			c := jj.Change{ID: "abcd1234", Change: "qpstuv", Description: "example second change"}
			wc := jj.Change{ID: "7890abcd", Change: "zzzz", Working: true}
			a.snapshot.Changes = []jj.Change{{ID: "efab1234", Change: "wxyz", Description: "example first change"}, c, wc}
			press(tcell.KeyRune, '4')
			a.setFilter(changes, "example")
			a.log.SetCurrentItem(1)
			a.showRevisionFiles(c, working.entries, false)
			revision := a.revisionFiles[changes]
			assertView(changes, revision.list)
			if len(revision.marked) != 0 || revision.collapsed["dir"] || a.filter(changes) != "" {
				t.Fatal("revision browser inherited working-copy state or Changes filter")
			}
			a.setFilter(changes, "two")
			revision.list.SetCurrentItem(1)
			press(tcell.KeyRune, ' ')
			press(tcell.KeyEnter, 0)
			if a.focus != preview || a.source != changes || a.selectedRevision().ID != c.ID {
				t.Fatal("historical file preview lost its revision context")
			}
			press(tcell.KeyEsc, 0)
			assertView(changes, revision.list)
			press(tcell.KeyRune, 'z')
			assertView(changes, revision.list)
			if a.body.GetItemCount() != 1 || !strings.Contains(a.footerText(), "Unzoom: [aqua]z[-]") {
				t.Fatal("z did not expand the revision browser")
			}
			press(tcell.KeyRune, '2')
			assertView(files, working.list)
			if a.body.GetItemCount() != 1 {
				t.Fatal("switching panes exited zoom")
			}
			press(tcell.KeyRune, 'z')
			assertView(files, working.list)
			wantPanes := 2
			if narrow {
				wantPanes = 1
			}
			if a.zoomed || a.body.GetItemCount() != wantPanes {
				t.Fatal("z did not restore the normal layout")
			}
			if f, ok := working.file(); !ok || f.Path != "dir/one" || len(working.marked) != 2 || !working.collapsed["."] || a.filter(files) != "one" {
				t.Fatal("working-copy browser lost state")
			}
			press(tcell.KeyRune, '4')
			assertView(changes, revision.list)
			if f, ok := revision.file(); !ok || f.Path != "dir/two" || len(revision.marked) != 1 || !revision.marked[f.Path] || a.filter(changes) != "two" {
				t.Fatal("revision browser lost state")
			}
			press(tcell.KeyEsc, 0)
			assertView(changes, revision.list)
			if a.filter(changes) != "" {
				t.Fatal("first Esc should clear file search")
			}
			press(tcell.KeyEsc, 0)
			assertView(changes, a.log)
			if a.revisionFiles[changes] != nil || a.change().ID != c.ID || a.filter(changes) != "example" {
				t.Fatal("Esc did not restore the Changes selection and filter")
			}

			a.showRevisionFiles(c, working.entries, false)
			press(tcell.KeyRune, '3')
			a.showBookmarkHistory(jj.Ref{Name: "example", Target: c.ID}, []jj.Change{c})
			h := a.refHistory
			assertView(bookmarks, h.list)
			a.diff = true
			press(tcell.KeyRune, 'V')
			if a.focus != preview || a.screen.GetFocus() != a.previewView || a.diff || a.selectedRevision().ID != c.ID {
				t.Fatal("v did not open the shared summary for the selected revision")
			}
			press(tcell.KeyEsc, 0)
			assertView(bookmarks, h.list)
			a.setFilter(bookmarks, "second")
			a.showRevisionFiles(a.changeInPane(bookmarks), working.entries, false)
			b := a.revisionFiles[bookmarks]
			assertView(bookmarks, b.list)
			if !strings.Contains(a.footerText(), "Restore→@: [aqua]r[-]") {
				t.Fatal("checkout is not available in the changed-files view")
			}
			press(tcell.KeyRune, ' ')
			if len(b.marked) == 0 || a.selectedRevision().ID != c.ID {
				t.Fatal("bookmark file browser lost its marks or revision")
			}
			press(tcell.KeyRune, '@')
			assertView(changes, a.log)
			if a.change().ID != wc.ID || a.selectedRevision().ID != wc.ID || a.filter(changes) != "" {
				t.Fatal("@ did not clear the Changes filter and select the working copy")
			}
			press(tcell.KeyRune, '3')
			assertView(bookmarks, b.list)
			press(tcell.KeyEsc, 0)
			assertView(bookmarks, h.list)
			if a.filter(bookmarks) != "second" {
				t.Fatal("Esc did not preserve the bookmark history filter")
			}
			press(tcell.KeyEsc, 0)
			assertView(bookmarks, h.list)
			if a.filter(bookmarks) != "" {
				t.Fatal("Esc did not clear the history filter")
			}
			press(tcell.KeyEsc, 0)
			assertView(bookmarks, a.refs)
		})
	}
}

type pasteScreen struct {
	tcell.SimulationScreen
	enabled bool
}

func (s *pasteScreen) EnablePaste() {
	s.SimulationScreen.EnablePaste()
	s.enabled = true
}

func TestBracketedCommitMessagePaste(t *testing.T) {
	screen := &pasteScreen{SimulationScreen: tcell.NewSimulationScreen("")}
	a := &app{screen: tview.NewApplication().SetScreen(&keyboardScreen{Screen: screen}), pages: tview.NewPages(), footer: textView(), focus: changes}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	saved := ""
	a.descriptionInput("Commit", "Marked files: 1", "old description", func(value string) { saved = value })
	field := a.input.(*tview.TextArea)
	changes := 0
	field.SetChangedFunc(func() { changes++ })
	a.screen.SetRoot(a.pages, true).SetFocus(field)
	finished := make(chan error, 1)
	go func() { finished <- runScreen(a.screen) }()
	defer func() {
		a.screen.Stop()
		if err := <-finished; err != nil {
			t.Error(err)
		}
	}()
	a.screen.QueueUpdateDraw(func() { field.Select(0, field.GetTextLength()) })
	if !screen.enabled {
		t.Fatal("startup did not enable bracketed paste on the attached screen")
	}
	message := "New subject\n\nBody with unicode: café 日本語 and literal [red].\nNext line\nLast line"
	screen.PostEventWait(tcell.NewEventPaste(true))
	for _, ch := range "New subject\n\nBody with unicode: café 日本語 and literal [red].\r\nNext line\rLast line" {
		if ch == '\n' {
			screen.PostEventWait(tcell.NewEventKey(tcell.KeyCtrlJ, 0, tcell.ModCtrl))
		} else {
			screen.PostEventWait(tcell.NewEventKey(tcell.KeyRune, ch, tcell.ModNone))
		}
	}
	shortcut := make(chan tcell.Key, 1)
	a.screen.QueueUpdate(func() {
		a.screen.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
			shortcut <- e.Key()
			return nil
		})
	})
	screen.PostEventWait(tcell.NewEventPaste(false))
	screen.PostEventWait(tcell.NewEventKey(tcell.KeyCtrlJ, 0, tcell.ModCtrl))
	select {
	case key := <-shortcut:
		if key != tcell.KeyCtrlJ {
			t.Fatalf("Ctrl+J after paste became %v", key)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("did not receive Ctrl+J after paste")
	}
	a.screen.QueueUpdateDraw(func() {
		if changes != 1 {
			t.Errorf("paste fired %d changes, want one batch", changes)
		}
		if saved != "" || a.input != field {
			t.Error("pasted newlines submitted the form")
		}
		field.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), nil)
		if saved != message {
			t.Errorf("saved %q, want %q", saved, message)
		}
	})
}

func TestRewordSelectsExistingDescription(t *testing.T) {
	const old = "Original subject\n\nOriginal body"
	for _, tc := range []struct {
		name string
		move tcell.Key
		want string
	}{
		{"replace", tcell.KeyRune, "x"},
		{"append after moving right", tcell.KeyRight, old + "x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: changes}
			for p := range a.views {
				a.views[p] = listView(false)
			}
			var saved string
			a.descriptionInput("Save", "Change:", old, func(value string) { saved = value })
			field := a.input.(*tview.TextArea)
			input := field.InputHandler()
			if tc.move != tcell.KeyRune {
				input(tcell.NewEventKey(tc.move, 0, tcell.ModNone), nil)
			}
			input(tcell.NewEventKey(tcell.KeyRune, 'x', tcell.ModNone), nil)
			input(tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone), nil)
			if saved != tc.want {
				t.Fatalf("saved %q, want %q", saved, tc.want)
			}
		})
	}
}

func TestANSIMarkup(t *testing.T) {
	diff := "\x1b[38;5;1m-old\x1b[39m\n\x1b[38;5;2m+[red]\x1b[39m\n\x1b[2J"
	colored := ansiMarkup(diff)
	if got, want := tview.NewTextView().SetDynamicColors(true).SetText(colored).GetText(true), "-old\n+[red]\n"; got != want {
		t.Fatalf("visible diff = %q, want %q", got, want)
	}
	for _, line := range []string{"[maroon:]-old", "[green:]+" + tview.Escape("[red]")} {
		if !strings.Contains(colored, line) {
			t.Errorf("missing %q in %q", line, colored)
		}
	}
}

func TestPreviewHeader(t *testing.T) {
	c := jj.Change{Change: "qpstuvwxyz", ChangePrefix: "qp", ID: "abcd1234567890", IDPrefix: "abc"}
	want := "Change: [fuchsia::b]qp[-::-]stuvwxyz\nCommit: [blue::b]abc[-::-]d1234567890\n\n"
	if got := previewHeader(c); got != want {
		t.Fatalf("header = %q, want %q", got, want)
	}
}

func TestImmutableActionWarningsRemainVisible(t *testing.T) {
	for _, action := range []string{"reword", "squash", "abandon"} {
		t.Run(action, func(t *testing.T) {
			a := &app{focus: changes, log: revisionListView(), footer: textView(), footerWidth: 80, changesShown: []jj.Change{{ID: "published", Immutable: true}}}
			for p := range a.views {
				a.views[p] = listView(false)
			}
			a.views[changes] = a.log
			a.log.AddItem("published", "", 0, nil)
			switch action {
			case "reword":
				a.reword()
			case "squash":
				a.squash()
			case "abandon":
				a.abandon()
			}
			a.footer.SetDynamicColors(true)
			text := a.footer.GetText(true)
			if !strings.HasPrefix(text, "Cannot "+action+":") || !strings.Contains(text, "immutable") || a.busy || a.modal != nil || a.input != nil {
				t.Fatalf("missing immutable warning: %q", text)
			}
			screen := tcell.NewSimulationScreen("")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(80, 1)
			a.footer.SetRect(0, 0, 80, 1)
			a.footer.Draw(screen)
			var rendered strings.Builder
			for x := 0; x < 80; x++ {
				ch, _, _, _ := screen.GetContent(x, 0)
				rendered.WriteRune(ch)
			}
			if !strings.Contains(rendered.String(), "immutable") {
				t.Fatalf("warning not rendered: %q", rendered.String())
			}
			for _, width := range []int{20, 40, 80, 120} {
				a.footerWidth = width
				text := a.footerText()
				if tview.TaggedStringWidth(text) > width || !strings.Contains(text, "Cannot") {
					t.Fatalf("warning lost at width %d: %q", width, text)
				}
			}
		})
	}
}

func TestWorkingSummary(t *testing.T) {
	snapshot := jj.Snapshot{Files: []jj.File{{Status: "A"}, {Status: "A"}, {Status: "R"}}}
	if got, want := workingSummary(snapshot), "[green]2[-] added  [yellow]0[-] modified  [red]0[-] deleted\n1 renamed  0 copied"; got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
}

func TestFooterHints(t *testing.T) {
	a := &app{focus: files, message: "[red]"}
	a.workingFiles = a.newFileBrowser(files, "Empty")
	a.workingFiles.entries = []jj.File{{Path: "file.txt"}}
	a.workingFiles.render()
	a.workingFiles.list.SetCurrentItem(1)
	markup := a.footerText()
	if !strings.Contains(markup, "Mark: [aqua]<space>[-] [gray]|[-]") {
		t.Fatalf("missing key and separator styles: %q", markup)
	}
	view := tview.NewTextView().SetDynamicColors(true)
	if got, want := view.SetText(markup).GetText(true), "Open: <enter> | Patch: p | Mark: <space> | Commit: c | Amend: a | Absorb: A | Pick hunks: h | History: H | Edit: E | Find: / | Filter: Ctrl+S | Tabs: [ ] | Discard: d | Select: v | Zoom: z | Minimize: - | Go to: @ | [red] | Help: ?"; got != want {
		t.Fatalf("footer = %q, want %q", got, want)
	}
	a.footerWidth = 32
	if got := view.SetText(a.footerText()).GetText(true); got != "[red] | Open: <enter> | Help: ?" {
		t.Fatalf("narrow footer = %q", got)
	}
	a.footerWidth = 0
	a.focus = changes
	if got := view.SetText(a.footerText()).GetText(true); !strings.HasPrefix(got, "Files: <enter> | Patch: p | New: n | Edit: e") {
		t.Fatalf("missing Changes shortcuts: %q", got)
	}
	a.focus, a.tab = bookmarks, 1
	if got := view.SetText(a.footerText()).GetText(true); !strings.HasPrefix(got, "History: <enter> | Checkout: <space> | Fetch: f | Track: u | Remotes: m") {
		t.Fatalf("missing Remotes shortcuts: %q", got)
	}
}

func TestFollowToggleAndLabel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: bookmarks, refs: listView(false), busy: true, snapshot: jj.Snapshot{Changes: []jj.Change{{ID: "working", Working: true}}}}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.views[bookmarks] = a.refs
	a.snapshot.Bookmarks = []jj.Ref{{Name: "main", Target: "working"}}
	a.renderRefs()
	a.tug()
	if a.modal == nil || !strings.Contains(a.modal.title, "Working copy") {
		t.Fatal("working-copy t must open follow controls")
	}
	a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	settings, err := config.Load()
	if err != nil || !settings.Bookmarks.FollowNearest || !strings.Contains(a.followLabel(), tview.Escape("[follows main]")) {
		t.Fatalf("toggle not persisted: %v", err)
	}
	a.followUntil = time.Now().Add(time.Second)
	if !strings.Contains(a.followLabel(), "[green]") {
		t.Fatal("successful follow must highlight label")
	}
	a.followUntil = time.Now().Add(-time.Second)
	if strings.Contains(a.followLabel(), "[green]") {
		t.Fatal("highlight must expire")
	}
	a.tug()
	a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	if a.followLabel() != "" {
		t.Fatal("disabled follow label visible")
	}
}

func TestFollowNewWithNativeRepository(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "config.toml"))
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[user]\nname='Test'\nemail='test@example.invalid'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "repo")
	if out, err := exec.Command("jj", "git", "init", repo).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	runner, err := jj.Open(repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"describe", "-m", "base"}, {"bookmark", "create", "main"}, {"new"}} {
		if result := runner.JJ(false, false, args...); result.Err != nil {
			t.Fatal(result.Stderr)
		}
	}
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	flash := false
	a := &app{runner: runner, snapshot: snapshot, focus: bookmarks, screen: tview.NewApplication().SetScreen(tcell.NewSimulationScreen("")), pages: tview.NewPages(), footer: textView(), previewView: textView(), body: tview.NewFlex(), left: tview.NewFlex(), right: tview.NewFlex(), refs: listView(false), log: revisionListView(), journal: listView(false), statusView: textView(), follow: config.BookmarkSettings{FollowNearest: true, FollowFlash: &flash}}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
	a.screen.SetRoot(a.pages, true)
	finished := make(chan error, 1)
	go func() { finished <- a.screen.Run() }()
	defer func() {
		a.screen.Stop()
		if err := <-finished; err != nil {
			t.Error(err)
		}
	}()
	for step := 0; step < 4; step++ {
		a.screen.QueueUpdateDraw(func() {
			args := []string{"new", a.snapshot.Working().ID}
			if step >= 2 {
				if err := os.WriteFile(filepath.Join(repo, "work.txt"), []byte(fmt.Sprint(step)), 0600); err != nil {
					t.Error(err)
				}
				var err error
				a.snapshot, _, err = runner.Snapshot()
				if err != nil {
					t.Error(err)
				}
				args = jj.CommitFiles("commit", []string{"work.txt"})
				if step == 3 {
					args = jj.AmendFiles(a.snapshot.Working().ID, a.snapshot.Working().Parents[0], []string{"work.txt"})
				}
			}
			a.executeFollowing(commitOptions{}, args, a.sameChange(a.snapshot.Working(), false), nil)
		})
		deadline := time.Now().Add(8 * time.Second)
		for {
			done := false
			a.screen.QueueUpdateDraw(func() { done = !a.busy && !a.working && a.afterRead == nil })
			if done {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("follow timed out")
			}
			time.Sleep(time.Millisecond)
		}
		var failed string
		a.screen.QueueUpdateDraw(func() {
			failed = a.message
			if !a.followUntil.IsZero() {
				t.Error("disabled flash should not pulse")
			}
		})
		parent, err := jj.Lookup(runner.Changes("@-"))
		if err != nil {
			t.Fatal(err)
		}
		ref, err := jj.Lookup(runner.Changes("main"))
		if err != nil || ref.ID != parent.ID {
			t.Fatalf("bookmark not following @-: %v %s", err, failed)
		}
	}
}

func TestAbandonDivergentRevision(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "config.toml"))
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[user]\nname='Test'\nemail='test@example.invalid'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "repo")
	if out, err := exec.Command("jj", "git", "init", repo).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	runner, err := jj.Open(repo)
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) jj.Result {
		t.Helper()
		result := runner.JJ(false, false, args...)
		if result.Err != nil {
			t.Fatalf("jj %v: %s", args, result.Stderr)
		}
		return result
	}
	run("describe", "-m", "original")
	original, err := jj.Lookup(runner.Changes("@"))
	if err != nil {
		t.Fatal(err)
	}
	op := strings.TrimSpace(run("op", "log", "--no-graph", "--limit", "1", "-T", "id").Stdout)
	run("describe", "-m", "left")
	run("--at-op", op, "describe", "-m", "right")
	run("status")
	variants, err := jj.DecodeChanges(runner.Changes("change_id(" + original.Change + ")"))
	if err != nil || len(variants) != 2 {
		t.Fatalf("expected two divergent revisions: %+v %v", variants, err)
	}
	if _, err := jj.Lookup(runner.Changes(original.Change)); err == nil {
		t.Fatal("bare divergent change ID should be ambiguous")
	}
	var selected, sibling jj.Change
	for _, change := range variants {
		if change.Working {
			sibling = change
		} else {
			selected = change
		}
	}
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	a := &app{runner: runner, snapshot: snapshot, focus: changes, screen: tview.NewApplication().SetScreen(tcell.NewSimulationScreen("")), pages: tview.NewPages(), footer: textView(), previewView: textView(), body: tview.NewFlex(), left: tview.NewFlex(), right: tview.NewFlex(), refs: listView(false), log: revisionListView(), journal: listView(false), statusView: textView()}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
	if err := a.sameChange(selected, true)(); err != nil {
		t.Fatalf("exact divergent selection rejected: %v", err)
	}
	if err := a.sameChange(original, false)(); err == nil {
		t.Fatal("hidden predecessor must remain stale")
	}
	a.renderChanges()
	for i, change := range snapshot.Changes {
		if change.ID == selected.ID {
			a.log.SetCurrentItem(i)
			break
		}
	}
	a.screen.SetRoot(a.pages, true)
	finished := make(chan error, 1)
	go func() { finished <- a.screen.Run() }()
	defer func() {
		a.screen.Stop()
		if err := <-finished; err != nil {
			t.Error(err)
		}
	}()
	a.screen.QueueUpdateDraw(func() {
		a.abandon()
		if a.modal == nil || a.modal.title != "Abandon change?" {
			t.Error("missing abandon confirmation")
			return
		}
		a.modal.view.SetCurrentItem(1)
		a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	})
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for {
			done := false
			a.screen.QueueUpdateDraw(func() { done = !a.busy && !a.working && a.afterRead == nil })
			if done {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("action timed out")
			}
			time.Sleep(time.Millisecond)
		}
	}
	wait()
	visible, err := jj.DecodeChanges(runner.Changes("change_id(" + original.Change + ") & ::visible_heads()"))
	if err != nil || len(visible) != 1 || visible[0].ID != sibling.ID {
		t.Fatalf("abandon must remove only selected variant: %+v %v", visible, err)
	}
	a.screen.QueueUpdateDraw(func() {
		if !strings.Contains(a.message, "Abandoned change") {
			t.Errorf("missing success feedback: %s", a.message)
		}
		a.mutate([]string{"abandon", selected.ID}, a.sameChange(selected, true))
	})
	wait()
	a.screen.QueueUpdateDraw(func() {
		if !strings.Contains(a.message, "Action not run:") {
			t.Errorf("missing blocked action feedback: %s", a.message)
		}
		found := false
		for _, entry := range a.entries {
			if strings.Contains(entry.details, "Action blocked before execution") && entry.failed {
				found = true
			}
		}
		if !found {
			t.Error("preflight rejection missing from command log")
		}
	})
}

func TestFetchRebasePreviewWithNativeQuery(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "config.toml"))
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[user]\nname='Test'\nemail='test@example.invalid'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "repo")
	if out, err := exec.Command("jj", "git", "init", repo).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	runner, err := jj.Open(repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"describe", "-m", "base"}, {"bookmark", "create", "base"}, {"new", "-m", "remote tip"}, {"bookmark", "create", "main"}, {"new", "base", "-m", "local work"}, {"new"}} {
		if result := runner.JJ(false, false, args...); result.Err != nil {
			t.Fatal(result.Stderr)
		}
	}
	dest, err := jj.Lookup(runner.Changes("main"))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	a := &app{runner: runner, snapshot: snapshot, focus: bookmarks, screen: tview.NewApplication().SetScreen(tcell.NewSimulationScreen("")), pages: tview.NewPages(), footer: textView(), previewView: textView()}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.refs = a.views[bookmarks].(*styledList)
	a.screen.SetRoot(a.pages, true)
	finished := make(chan error, 1)
	go func() { finished <- a.screen.Run() }()
	defer func() {
		a.screen.Stop()
		if err := <-finished; err != nil {
			t.Error(err)
		}
	}()
	a.screen.QueueUpdateDraw(func() {
		a.previewFetchRebase(snapshot.Working(), jj.Ref{Name: "main", Remote: "origin", Target: dest.ID, Change: dest.Change, IDPrefix: dest.IDPrefix, ChangePrefix: dest.ChangePrefix, Tracked: true}, runner.Root)
	})
	deadline := time.Now().Add(5 * time.Second)
	for {
		done := false
		a.screen.QueueUpdateDraw(func() {
			done = !a.working
			if done {
				if a.modal == nil {
					t.Errorf("missing branch confirmation: %s", a.message)
					return
				}
				change, commit := revisionLabels(dest, true)
				if !strings.Contains(a.modal.rows[3].markup, "main@origin "+change+" "+commit) {
					t.Errorf("missing destination identifiers: %s", a.modal.rows[3].markup)
				}
				moves := 0
				for _, row := range a.modal.rows {
					if strings.HasPrefix(row.title, "Move:") {
						moves++
					}
				}
				if moves != 2 || a.modal.view.GetCurrentItem() != 0 || a.modal.rows[0].title != "Cancel" {
					t.Errorf("confirmation moves=%d; must show local work and @, default Cancel", moves)
				}
			}
		})
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("branch preview timed out")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestFetchAndRebase(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: bookmarks}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.refs = a.views[bookmarks].(*styledList)
	a.snapshot.Remotes = []string{"origin"}
	a.snapshot.Changes = []jj.Change{{ID: "working", Working: true, Parents: []string{"old"}}}
	a.snapshot.Bookmarks = []jj.Ref{
		{Name: "main", Remote: "origin", Target: "new", Tracked: true},
		{Name: "other", Remote: "upstream", Target: "other", Tracked: true},
		{Name: "untracked", Remote: "origin", Target: "ignore"},
		{Name: "conflicted", Remote: "origin", Target: "ignore", Tracked: true, Conflict: true},
	}
	pick := func(row int) {
		t.Helper()
		a.modal.view.SetCurrentItem(row)
		a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	}
	a.fetch()
	pick(0)
	if a.modal.rows[0].title != "Fetch only" || a.modal.rows[1].title != "Fetch and rebase…" {
		t.Fatal("fetch must offer an explicit update choice, defaulting to fetch only")
	}
	a.closeMenu()
	a.working = true
	a.rebaseFromRemote("origin")
	if a.afterRead == nil || a.pendingLabel != "Preview branch rebase" {
		t.Fatal("single eligible bookmark must request branch preview")
	}
	a.afterRead, a.pendingValid = nil, nil
	a.pendingLabel = ""
	a.working = false
	a.snapshot.Bookmarks = append(a.snapshot.Bookmarks, jj.Ref{Name: "topic", Remote: "origin", Target: "topic", Tracked: true})
	a.rebaseFromRemote("origin")
	if a.modal == nil || len(a.modal.rows) != 2 {
		t.Fatal("multiple eligible bookmarks must require a picker")
	}
	a.working = true
	pick(1)
	if a.pendingLabel != "Preview branch rebase" {
		t.Fatal("chosen remote bookmark must request branch preview")
	}
	a.afterRead, a.pendingValid = nil, nil
	a.pendingLabel = ""
	a.working = false
	a.snapshot.Bookmarks = a.snapshot.Bookmarks[:1]
	a.snapshot.Changes[0].Parents = []string{"new"}
	a.rebaseFromRemote("origin")
	if a.modal != nil || !strings.Contains(a.message, "already based") {
		t.Fatal("already-updated working copy must not offer a rebase")
	}
	a.snapshot.Bookmarks = nil
	a.rebaseFromRemote("origin")
	if a.modal != nil || !strings.Contains(a.message, "no unconflicted tracked") {
		t.Fatal("missing eligible bookmarks must not rebase")
	}
}

func TestDeleteTagConfirmation(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: bookmarks, tab: 2}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.refs = a.views[bookmarks].(*styledList)
	a.refs.AddItem("v1", "", 0, nil)
	a.refsShown = []jj.Ref{{Name: "v1", Target: "abc"}}
	a.bindings = a.defaultBindings()
	if a.keys(tcell.NewEventKey(tcell.KeyRune, 'd', 0)) != nil || a.modal == nil || a.modal.title != "Delete Tag?" {
		t.Fatal("d must confirm local tag deletion")
	}
	if a.modal.view.GetCurrentItem() != 0 || a.modal.rows[0].title != "Cancel" || !strings.Contains(a.modal.rows[3].title, "Remote tags are unchanged") {
		t.Fatal("tag deletion must default to Cancel and explain remote effects")
	}
	a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	if a.modal != nil || a.busy {
		t.Fatal("Cancel must close without mutation")
	}
	a.refsShown[0].Remote = "origin"
	a.removeRef()
	if a.modal != nil {
		t.Fatal("remote-only tags must not offer local deletion")
	}
}

func TestOperationSelectionAndConfirmation(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: changes}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.operationLog.active = true
	log := a.nativeLog(changes)
	log.head = "current"
	log.operations = []jj.Operation{
		{ID: "current", Current: true, User: "user@host", Workspace: "default", Label: "latest"},
		{ID: "older", User: "user@host", Workspace: "default", Label: "older"},
		{ID: "other", User: "other@machine", Workspace: "other", Label: "remote operation"},
	}
	a.renderOperations()
	first, _ := log.list.GetItemText(0)
	other, _ := log.list.GetItemText(2)
	if strings.Contains(first, "user@host") || strings.Contains(first, "default") || !strings.Contains(other, "other@machine") || !strings.Contains(other, "other") {
		t.Fatalf("operation identity visibility: %q / %q", first, other)
	}
	a.operationAction(true)
	if a.modal != nil {
		t.Fatal("restoring current operation should be a no-op")
	}
	log.list.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, 0), nil)
	a.operationAction(true)
	if a.modal == nil || a.modal.title != "Restore selected operation?" || !strings.Contains(a.modal.rows[2].title, "older") {
		t.Fatal("restore did not confirm exact selected operation")
	}
	a.closeMenu()
	if a.screen.GetFocus() != log.list {
		t.Fatal("cancel did not restore operation selection focus")
	}
	a.operationAction(false)
	if a.modal == nil || a.modal.title != "Undo latest operation?" || !strings.Contains(a.modal.rows[2].title, "not the selected row") {
		t.Fatal("undo confirmation did not distinguish latest from selected")
	}
	a.closeMenu()
	a.setFilter(changes, "older")
	if len(log.shown) != 1 || log.shown[0].ID != "older" {
		t.Fatal("filtered operation selection lost its ID")
	}
	log.head = ""
	a.operationAction(true)
	if a.modal != nil {
		t.Fatal("unloaded operation log offered restore")
	}
}

func TestTerminalDefaultBackground(t *testing.T) {
	list := listView(false)
	list.AddItem("bookmark", "", 0, nil)
	list.SetSelectedStyle(tcell.StyleDefault)
	for _, tc := range []struct {
		name string
		view tview.Primitive
	}{
		{"box", tview.NewBox()},
		{"layout", tview.NewFlex()},
		{"pages", tview.NewPages()},
		{"text", textView().SetText("preview")},
		{"footer", tview.NewTextView().SetText("Help: ?")},
		{"list", list},
	} {
		t.Run(tc.name, func(t *testing.T) {
			screen := tcell.NewSimulationScreen("")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(30, 5)
			tc.view.SetRect(0, 0, 30, 5)
			tc.view.Draw(screen)
			for y := 0; y < 5; y++ {
				for x := 0; x < 30; x++ {
					_, _, style, _ := screen.GetContent(x, y)
					if _, bg, _ := style.Decompose(); bg != tcell.ColorDefault {
						t.Fatalf("background at %d,%d = %v, want terminal default", x, y, bg)
					}
				}
			}
		})
	}
}

func TestConfiguredSelectionHighlights(t *testing.T) {
	defer configureSelection(config.SelectionSettings{})
	cursor, marked := 240, 235
	configureSelection(config.SelectionSettings{Cursor: &cursor, Marked: &marked})
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(30, 8)
	list := listView(false)
	list.AddItem("[navy]blue[-]", "", 0, nil)
	list.AddItem("marked", "", 0, nil)
	list.markedRows = map[int]bool{1: true}
	original := list.copyText()
	list.setSearch("blue")
	list.SetBorder(true)
	list.SetRect(0, 0, 30, 6)
	list.Draw(screen)
	if ch, _, _, _ := screen.GetContent(0, 1); ch != tview.Borders.Vertical {
		t.Fatalf("list border = %q", ch)
	}
	_, _, style, _ := screen.GetContent(1, 1)
	if fg, bg, attrs := style.Decompose(); fg != tcell.ColorNavy || bg != tcell.PaletteColor(cursor) || attrs&tcell.AttrUnderline == 0 {
		t.Fatalf("cursor style = %v", style)
	}
	list.setSearch("marked")
	list.Draw(screen)
	if list.copyText() != original {
		t.Fatal("highlighting changed copied text")
	}
	_, _, style, _ = screen.GetContent(1, 2)
	if _, bg, attrs := style.Decompose(); bg != tcell.PaletteColor(marked) || attrs&tcell.AttrUnderline == 0 {
		t.Fatalf("marked style = %v", style)
	}
	list.SetCurrentItem(1)
	list.Draw(screen)
	if ch, _, _, _ := screen.GetContent(0, 1); ch != tview.Borders.Vertical {
		t.Fatal("previous row border changed")
	}
	if ch, _, _, _ := screen.GetContent(0, 2); ch != tview.Borders.Vertical {
		t.Fatal("selected row border changed")
	}
	view := textView().SetText("one\ntwo")
	view.SetBorder(true).SetRect(0, 0, 30, 6)
	a := &app{focus: preview}
	a.views[preview] = view
	view.Draw(screen)
	a.drawTextSelection(screen)
	if ch, _, _, _ := screen.GetContent(0, 1); ch != tview.Borders.Vertical {
		t.Fatal("text cursor changed border")
	}
	_, _, style, _ = screen.GetContent(1, 1)
	if _, bg, _ := style.Decompose(); bg != tcell.PaletteColor(cursor) {
		t.Fatalf("text cursor style = %v", style)
	}
}

func TestSharedListSelectionStyle(t *testing.T) {
	for _, name := range []string{"files", "bookmarks", "command log", "menu", "help", "suggestions"} {
		t.Run(name, func(t *testing.T) {
			screen := tcell.NewSimulationScreen("")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(40, 12)
			list := listView(false)
			switch name {
			case "files":
				b := (&app{}).newFileBrowser(files, "No files")
				b.entries = []jj.File{{Path: "example.go", Status: "M"}}
				b.render()
				list = b.list
			case "bookmarks":
				a := &app{refs: list, snapshot: jj.Snapshot{Bookmarks: []jj.Ref{{Name: "example", Target: "abc"}}}}
				a.renderRefs()
			case "command log":
				list.SetSelectedFocusOnly(true)
				a := &app{journal: list, journalWidth: 30}
				a.record(jj.Result{Label: "first"}, jj.Result{Label: "second"})
			case "menu", "help":
				fillMenuList(list, []item{{title: "Enter  Open", markup: "[aqua]Open[-]"}, {title: "Esc  Close"}}, "", name == "help")
			case "suggestions":
				list.AddItem(tview.Escape("[red]example"), "", 0, nil)
				list.AddItem("other", "", 0, nil)
			}
			list.SetRect(0, 0, 40, 10)
			for _, active := range []bool{true, false} {
				stylePanel(list, name, active, false)
				list.Focus(nil)
				list.SetCurrentItem(0)
				list.List.SetSelectedStyle(tcell.StyleDefault)
				list.List.Draw(screen)
				list.List.SetSelectedStyle(selectionStyle(active))
				native := make([]tcell.Style, 40)
				for x := 1; x < 39; x++ {
					_, _, native[x], _ = screen.GetContent(x, 1)
				}
				list.Draw(screen)
				for x := 1; x < 39; x++ {
					_, _, got, _ := screen.GetContent(x, 1)
					want := native[x]
					if active {
						want = want.Background(tcell.PaletteColor(238)).Reverse(false)
					}
					if got != want {
						t.Fatalf("active %t: cell %d style = %v, want %v", active, x, got, want)
					}
				}
			}
			if name == "command log" {
				list.Blur()
				list.Draw(screen)
				_, _, style, _ := screen.GetContent(1, 1)
				fg, bg, attrs := style.Decompose()
				if fg != tcell.ColorGreen || bg == tcell.PaletteColor(238) || attrs&tcell.AttrReverse != 0 {
					t.Fatalf("unfocused command status lost native style: %v", style)
				}
				_, _, style, _ = screen.GetContent(5, 2)
				fg, _, _ = style.Decompose()
				if fg != tcell.ColorAqua {
					t.Fatalf("unselected command lost alternating color: %v", style)
				}
			}
		})
	}
}

func TestRevisionListSelectionStyle(t *testing.T) {
	for _, p := range []pane{changes, bookmarks} {
		for _, graph := range []bool{false, true} {
			for _, active := range []bool{false, true} {
				for _, marked := range []bool{false, true} {
					screen := tcell.NewSimulationScreen("")
					if err := screen.Init(); err != nil {
						t.Fatal(err)
					}
					screen.SetSize(40, 12)
					list := revisionListView()
					a := &app{log: list, refHistory: &changeHistory{list: list}}
					entries := []jj.Change{
						{ID: "first", Change: "first", Description: "first"},
						{ID: "second", Change: "second", Description: "second"},
					}
					if graph {
						for i := range entries {
							entries[i].GraphHeader = "\x1b[31m○ revision\x1b[0m"
							entries[i].GraphDetail = "\x1b[34m│ 界e\u0301 description\x1b[0m"
						}
					}
					a.renderChangeList(list, entries, p, "", "first")
					if marked {
						setChangeMark(list, a.revisionMarks(p), 0, "first", true)
					}
					stylePanel(list, "Revisions", active, false)
					list.SetRect(0, 0, 40, 10)
					list.List.SetSelectedStyle(tcell.StyleDefault)
					list.List.Draw(screen)
					list.List.SetSelectedStyle(selectionStyle(active))
					native := make(map[[2]int]tcell.Style)
					for y := 1; y <= 2; y++ {
						for x := 1; x < 39; x++ {
							_, _, native[[2]int{x, y}], _ = screen.GetContent(x, y)
						}
					}
					list.Draw(screen)
					lines := 1
					if graph {
						lines = 2
					}
					for y := 1; y <= lines; y++ {
						for x := 1; x < 39; x++ {
							_, _, got, _ := screen.GetContent(x, y)
							expected := native[[2]int{x, y}]
							if active {
								expected = expected.Background(tcell.PaletteColor(238)).Reverse(false)
							} else if marked {
								expected = expected.Background(tcell.PaletteColor(234)).Reverse(false)
							}
							if got != expected {
								t.Fatalf("pane %d graph %t active %t marked %t: cell (%d,%d) style = %v, want %v", p, graph, active, marked, x, y, got, expected)
							}
						}
					}
					if marked {
						if marker, _, _, _ := screen.GetContent(1, 1); marker != '*' {
							t.Fatalf("selected mark = %q, want *", marker)
						}
					}
					if graph {
						wide, _, _, width := screen.GetContent(5, 2)
						base, combining, _, _ := screen.GetContent(7, 2)
						if wide != '界' || width != 2 || base != 'e' || !slices.Equal(combining, []rune{'\u0301'}) {
							t.Fatal("selection changed wide or combining text")
						}
						_, _, header, _ := screen.GetContent(3, 3)
						_, _, detail, _ := screen.GetContent(3, 4)
						fgHeader, _, _ := header.Decompose()
						fgDetail, _, _ := detail.Decompose()
						if fgHeader != tcell.ColorMaroon || fgDetail != tcell.ColorNavy {
							t.Fatalf("unselected native colors changed: %v, %v", fgHeader, fgDetail)
						}
					}
					list.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, 0), nil)
					list.Draw(screen)
					if list.GetCurrentItem() != 1 || list.GetItemCount() != 2 {
						t.Fatal("navigation must select one logical commit at a time")
					}
					_, _, got, _ := screen.GetContent(3, 1+lines)
					_, bg, attrs := got.Decompose()
					if active && (bg != tcell.PaletteColor(238) || attrs&tcell.AttrReverse != 0) {
						t.Fatal("selection style did not move with the commit")
					}
					if !active && graph {
						fg, _, _ := got.Decompose()
						if fg != tcell.ColorMaroon {
							t.Fatal("inactive selection lost native commit color")
						}
					}
					screen.Fini()
				}
			}
		}
	}
}

func TestMarkedRevisionRowsHighlightBeyondCursor(t *testing.T) {
	for _, graph := range []bool{false, true} {
		screen := tcell.NewSimulationScreen("")
		if err := screen.Init(); err != nil {
			t.Fatal(err)
		}
		defer screen.Fini()
		screen.SetSize(40, 12)
		list := revisionListView()
		a := &app{}
		entries := []jj.Change{{ID: "first"}, {ID: "second"}, {ID: "third"}}
		if graph {
			for i := range entries {
				entries[i].GraphHeader = "\x1b[31m○ revision\x1b[0m"
				entries[i].GraphDetail = "\x1b[34m│ description\x1b[0m"
			}
		}
		a.renderChangeList(list, entries, changes, "", "")
		marks := a.revisionMarks(changes)
		setChangeMark(list, marks, 0, "first", true)
		setChangeMark(list, marks, 1, "second", true)
		list.SetCurrentItem(2)
		list.SetRect(0, 0, 40, 10)
		lines := 1
		if graph {
			lines = 2
		}
		for _, clear := range []bool{false, true} {
			if clear {
				setChangeMark(list, marks, 0, "first", false)
			}
			list.Draw(screen)
			for i := range entries {
				for y := 1 + i*lines; y < 1+(i+1)*lines; y++ {
					for x := 1; x < 39; x++ {
						_, _, style, _ := screen.GetContent(x, y)
						_, bg, attrs := style.Decompose()
						want := tcell.PaletteColor(234)
						if i == 2 {
							want = tcell.PaletteColor(238)
						}
						if clear && i == 0 {
							if bg == want {
								t.Fatal("cleared mark retained its background")
							}
						} else if bg != want || attrs&tcell.AttrReverse != 0 {
							t.Fatalf("graph %t row %d cell (%d,%d): style %v", graph, i, x, y, style)
						}
					}
				}
			}
		}
	}
}

func TestRevisionListFillsViewportAfterResize(t *testing.T) {
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	list := revisionListView()
	list.SetBorder(true)
	list.ShowSecondaryText(true)
	for range 8 {
		list.AddItem("revision", "description", 0, nil)
	}
	list.SetCurrentItem(7)
	list.SetRect(0, 0, 30, 8)
	list.Draw(screen)
	if offset, _ := list.GetOffset(); offset != 5 {
		t.Fatalf("smaller pane starts at %d, want 5", offset)
	}
	list.SetRect(0, 0, 30, 18)
	list.Draw(screen)
	if offset, _ := list.GetOffset(); offset != 0 || list.GetCurrentItem() != 7 {
		t.Fatalf("expanded pane starts at %d with selection %d", offset, list.GetCurrentItem())
	}
}

func TestCommitFilterSuggestions(t *testing.T) {
	entries := []jj.Change{{ID: "abcd1234", Change: "qpstuv", Description: "Fix parser", Author: "Test", Email: "test@example.invalid", Bookmarks: []string{"main"}}}
	choices := commitFilterSuggestions("Commit Contains", entries, nil)
	if !slices.Equal(choices, []string{"Fix parser", "Test", "main", "test@example.invalid"}) {
		t.Fatalf("metadata suggestions must omit IDs: %v", choices)
	}
	paths := commitFilterSuggestions("Path", nil, []jj.File{{Path: "cmd/lj/main.go"}, {Path: "cmd/lj/main_test.go"}})
	if !slices.Equal(paths, []string{"cmd", "cmd/lj", "cmd/lj/main.go", "cmd/lj/main_test.go"}) {
		t.Fatalf("path suggestions: %v", paths)
	}
	if !fuzzyContains(paths[2], "CLMGO") || fuzzyContains(paths[2], "ogm") {
		t.Fatal("incorrect fuzzy path match")
	}
}

func TestConflictPreviewColors(t *testing.T) {
	body := "plain [red]\n<<<<<<< conflict 1 of 1\n+++++++ side 1\nleft\n%%%%%%% diff from base to side 2\n" + strings.Repeat(`\`, 7) + " to side 2\n-old\n+new\n context\n>>>>>>> conflict ends\nafter\n<<<<<<< ours\nours\n||||||| base\nbase\n=======\ntheirs\n>>>>>>> theirs\nafter git"
	want := map[int]tcell.Color{0: tcell.ColorDefault, 1: tcell.ColorYellow, 2: tcell.ColorGreen, 3: tcell.ColorGreen, 4: tcell.ColorAqua, 5: tcell.ColorAqua, 6: tcell.ColorRed, 7: tcell.ColorGreen, 8: tcell.ColorDefault, 9: tcell.ColorYellow, 10: tcell.ColorDefault, 11: tcell.ColorYellow, 12: tcell.ColorGreen, 13: tcell.ColorRed, 14: tcell.ColorRed, 15: tcell.ColorAqua, 16: tcell.ColorAqua, 17: tcell.ColorYellow, 18: tcell.ColorDefault}
	for _, tree := range []bool{false, true} {
		markup := filePreviewMarkup(body, jj.File{Status: "!"}, tree, false)
		view := textView().SetDynamicColors(true).SetTextColor(tcell.ColorDefault).SetText(markup)
		if view.GetText(true) != body {
			t.Fatal("conflict highlighting changed file text or interpreted literal markup")
		}
		screen := tcell.NewSimulationScreen("")
		if err := screen.Init(); err != nil {
			t.Fatal(err)
		}
		screen.SetSize(80, 24)
		view.SetRect(0, 0, 80, 24)
		view.Draw(screen)
		for y, expected := range want {
			_, _, style, _ := screen.GetContent(0, y)
			fg, _, _ := style.Decompose()
			if fg != expected {
				t.Errorf("tree=%t row %d color=%v, want %v", tree, y, fg, expected)
			}
		}
		screen.Fini()
	}
	if got := filePreviewMarkup("\x1b[31mremoved\x1b[0m", jj.File{Status: "M"}, false, false); got != ansiMarkup("\x1b[31mremoved\x1b[0m") {
		t.Fatal("ordinary diff no longer uses native ANSI formatting")
	}
}

func TestTargetRowsNativeContext(t *testing.T) {
	c := jj.Change{ID: "abc", Change: "qrs", Description: "Recent change", GraphHeader: "│ ○  qrs abc Test 2m main", GraphDetail: "│ │  Recent change"}
	a := &app{snapshot: jj.Snapshot{Changes: []jj.Change{c}, Bookmarks: []jj.Ref{{Name: "main", Target: c.ID}}}}
	rows := a.targetRows("", func(jj.Change) {})
	view := listView(false)
	fillMenuList(view, rows, "main", false)
	label, _ := view.GetItemText(0)
	for _, want := range []string{"│ ○", "2m", "main", "Recent change"} {
		if !strings.Contains(label, want) {
			t.Fatalf("target picker missing native context %q: %s", want, label)
		}
	}
}

func TestTargetRows(t *testing.T) {
	c := jj.Change{ID: "abcd123456", IDPrefix: "abc", Change: "qpstuvwxyz", ChangePrefix: "qp", Description: "Fix [red] parser"}
	a := &app{snapshot: jj.Snapshot{
		Changes:   []jj.Change{{ID: "working", Working: true}, c},
		Bookmarks: []jj.Ref{{Name: "main", Remote: "origin", Target: c.ID}},
		Tags:      []jj.Ref{{Name: "v1.2", Target: c.ID}},
	}}
	view := listView(false)
	var selected jj.Change
	rows := a.targetRows("", func(c jj.Change) { selected = c })
	if len(rows) != 2 {
		t.Fatalf("expected one row per revision; got %d", len(rows))
	}
	rows[0].pick()
	if selected.ID != c.ID || selected.Description != c.Description {
		t.Fatalf("named revision did not come first with its full description: %+v", selected)
	}
	shown := fillMenuList(view, rows, c.ID, false)
	if len(shown) != 1 || shown[0].detail != "" {
		t.Fatalf("expected one compact row when searching full ID, got %+v", shown)
	}
	got, _ := view.GetItemText(0)
	want, _ := changeRowLabels(c, "main@origin v1.2", false)
	if got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
	for _, query := range []string{"main@origin", "v1.2"} {
		if found := fillMenuList(view, rows, query, false); len(found) != 1 || found[0].markup != want {
			t.Errorf("search for %q did not find the named revision", query)
		}
	}
}

func TestTagSelectedRevision(t *testing.T) {
	for name, scope := range map[string]pane{"changes": changes, "bookmark history": bookmarkHistory} {
		t.Run(name, func(t *testing.T) {
			a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), log: revisionListView()}
			for p := range a.views {
				a.views[p] = listView(false)
			}
			rows := []jj.Change{{ID: "first-commit", Change: "first-change"}, {ID: "selected-commit", Change: "selected-change", Description: "Selected revision"}}
			a.focus, a.source = changes, changes
			a.changesShown = rows
			a.log.AddItem("first", "", 0, nil).AddItem("selected", "", 0, nil)
			a.log.SetCurrentItem(1)
			if scope == bookmarkHistory {
				a.focus, a.source = bookmarks, bookmarks
				a.refHistory = &changeHistory{list: a.log, shown: rows}
			}
			a.bindings = a.defaultBindings()
			if a.keys(tcell.NewEventKey(tcell.KeyRune, 'T', 0)) != nil || a.input == nil {
				t.Fatal("T did not open tag name input")
			}
			input := a.input.(*tview.InputField)
			if input.GetText() != "" {
				t.Fatal("unexpected tag input state")
			}
			screen := tcell.NewSimulationScreen("")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(100, 30)
			a.pages.SetRect(0, 0, 100, 30)
			a.pages.Draw(screen)
			var rendered strings.Builder
			for y := 0; y < 30; y++ {
				for x := 0; x < 100; x++ {
					r, _, _, _ := screen.GetContent(x, y)
					rendered.WriteRune(r)
				}
			}
			if !strings.Contains(rendered.String(), "Selected revision") || strings.Contains(rendered.String(), "first-commit") {
				t.Fatal("tag dialog did not show the selected target")
			}
			input.InputHandler()(tcell.NewEventKey(tcell.KeyEsc, 0, 0), nil)
			if a.input != nil || a.busy {
				t.Fatal("cancel did not close tag input without mutation")
			}
		})
	}
}

func TestBindings(t *testing.T) {
	a := &app{focus: changes}
	a.bindings = a.defaultBindings()
	a.loadCommands([]config.Command{{Label: "Collision", Scope: "changes", Key: "S"}, {Label: "Independent", Scope: "bookmarks", Key: "S"}, {Label: "Nav", Scope: "global", Key: "j"}})
	if a.commands[0].Key != "" || a.commands[1].Key != "S" || a.commands[2].Key != "" {
		t.Fatal(a.commands)
	}
	a.loadCommands([]config.Command{
		{Label: "Control digit", Scope: "global", Key: "<c-7>"},
		{Label: "Reserved control", Scope: "global", Key: "<c-r>"},
	})
	if a.commands[3].Key != "<c-7>" || a.commands[4].Key != "" {
		t.Fatal(a.commands)
	}
	called := false
	a.bindings[len(a.bindings)-1].run = func() { called = true }
	if a.keys(tcell.NewEventKey(tcell.KeyRune, '7', tcell.ModNone)) == nil || called {
		t.Fatal("plain 7 ran Ctrl+7 binding")
	}
	if a.keys(tcell.NewEventKey(tcell.KeyRune, '7', tcell.ModCtrl)) != nil || !called {
		t.Fatal("Ctrl+7 did not run its binding")
	}
	if keyName(tcell.NewEventKey(tcell.KeyRune, 'r', tcell.ModCtrl)) != "Ctrl+R" {
		t.Fatal("extended Ctrl+R did not resolve to the existing shortcut")
	}
	if keyName(tcell.NewEventKey(tcell.KeyRune, 'j', tcell.ModCtrl)) != "Ctrl+J" || keyName(tcell.NewEventKey(tcell.KeyRune, 'k', tcell.ModCtrl)) != "Ctrl+K" {
		t.Fatal("extended reorder shortcuts did not resolve")
	}
}

func TestCustomRevisionContext(t *testing.T) {
	a := &app{focus: changes, source: changes, log: revisionListView(), changesShown: []jj.Change{{ID: "abcd1234", Change: "qpstuv"}}}
	a.log.AddItem("selected", "", 0, nil)
	command := config.Command{Argv: []string{"show", "{commit_id}", "{change_id}"}}
	args, ok := a.customArgs(command)
	if !ok || args[1] != "abcd1234" || args[2] != "qpstuv" {
		t.Fatal(args, ok)
	}
	a.focus = history
	if _, ok := a.customArgs(command); ok {
		t.Fatal("accepted unavailable context")
	}
}

func TestCustomDiffRange(t *testing.T) {
	newest := jj.Change{ID: "aaa", Parents: []string{"bbb"}}
	oldest := jj.Change{ID: "bbb", Parents: []string{"ccc"}}
	a := &app{focus: changes, source: changes, log: revisionListView(), refs: listView(false)}
	a.changesShown = []jj.Change{newest, oldest}
	a.snapshot.Changes = append(slices.Clone(a.changesShown), jj.Change{ID: "eee", Working: true, Parents: []string{"fff"}})
	a.refsShown = []jj.Ref{{Name: "example", Target: "ddd"}}
	command := config.Command{Argv: []string{"review", "--base", "{diff_base}", "--head", "{diff_head}"}}
	assertRange := func(base, head string) {
		t.Helper()
		if args, ok := a.customArgs(command); !ok || !slices.Equal(args, []string{"review", "--base", base, "--head", head}) {
			t.Fatal(args, ok)
		}
	}
	assertRange("bbb", "aaa")
	a.markedChanges = map[string]bool{"aaa": true, "bbb": true}
	assertRange("bbb", "aaa")
	a.focus, a.source = bookmarks, bookmarks
	assertRange("ddd", "fff")
	a.focus = files
	assertRange("fff", "eee")
	a.focus = history
	if _, ok := a.customArgs(command); ok {
		t.Fatal("accepted unavailable diff context")
	}
}

func TestFooterStatusColors(t *testing.T) {
	a := &app{message: "Ready", messageColor: "green"}
	if got := a.footerText(); !strings.Contains(got, "[green]Ready[-]") {
		t.Fatal(got)
	}
	a.message, a.messageColor = "Command failed", "red"
	if got := a.footerText(); !strings.Contains(got, "[red]Command failed[-]") {
		t.Fatal(got)
	}
}

func TestCommitDraftSurvivesUnsuccessfulAttempts(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: files, busy: true}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.snapshot.Files = []jj.File{{Path: "example.go", Status: "M"}}
	a.snapshot.Changes = []jj.Change{{ID: "working", Working: true}}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.workingFiles.marked["example.go"] = true
	a.commitFiles()
	field := a.input.(*tview.TextArea)
	const message = "Keep this subject\n\nAnd this body"
	field.SetText(message, false)
	field.InputHandler()(tcell.NewEventKey(tcell.KeyEsc, 0, 0), nil)
	if a.commitDraft != message {
		t.Fatalf("cancel lost draft: %q", a.commitDraft)
	}
	clear(a.workingFiles.marked)
	a.commitFiles()
	if a.input != nil || a.commitDraft != message {
		t.Fatal("missing marks lost draft or opened input")
	}
	a.workingFiles.marked["example.go"] = true
	a.commitFiles()
	field = a.input.(*tview.TextArea)
	if field.GetText() != message {
		t.Fatalf("retry restored %q, want %q", field.GetText(), message)
	}
	field.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	if a.commitDraft != message || a.input != nil {
		t.Fatal("rejected command lost draft")
	}
	a.commitFiles()
	if got := a.input.(*tview.TextArea).GetText(); got != message {
		t.Fatalf("command retry restored %q, want %q", got, message)
	}
}

func TestCommitWithoutMarksShowsWarning(t *testing.T) {
	a := &app{focus: files, footer: textView()}
	a.workingFiles = a.newFileBrowser(files, "No files")
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.commitFiles()
	if got := a.footerText(); !strings.Contains(got, "[yellow]Mark files with Space first[-]") {
		t.Fatal(got)
	}
}

func TestResetAndReferenceCheckout(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), previewView: textView(), refs: listView(false), log: revisionListView(), busy: true}
	for i := range a.views {
		a.views[i] = listView(false)
	}
	a.snapshot.Changes = []jj.Change{{ID: "working", Change: "wc", Working: true}}
	a.changesShown = []jj.Change{{ID: "target", Change: "change", Immutable: true}}
	a.log.AddItem("target", "", 0, nil)
	a.bindings = a.defaultBindings()
	a.focus = changes
	if a.keys(tcell.NewEventKey(tcell.KeyRune, 'g', 0)) != nil || a.modal == nil || len(a.modal.rows) != 3 || a.modal.rows[0].title != "Abort" {
		t.Fatal("g did not open reset with Abort as default")
	}
	a.modal.rows[0].pick()
	a.closeMenu()
	for _, index := range []int{1, 2} {
		a.resetWorkingCopy()
		pick := a.modal.rows[index].pick
		a.closeMenu()
		pick()
		if a.modal == nil || !strings.Contains(a.modal.rows[3].title, "Bookmarks and tags stay unchanged") || a.modal.rows[0].title != "Cancel" {
			t.Fatal("reset lacks confirmation and bookmark preservation warning")
		}
		a.closeMenu()
	}
	for tab := 0; tab < 3; tab++ {
		a.focus, a.tab = bookmarks, tab
		r := jj.Ref{Name: "sample", Target: "target", Change: "change"}
		if tab == 1 {
			r.Remote = "origin"
		}
		a.refsShown = []jj.Ref{r}
		a.refs.Clear()
		a.refs.AddItem("sample", "", 0, nil)
		if tab == 2 {
			a.keys(tcell.NewEventKey(tcell.KeyRune, ' ', 0))
		} else {
			a.checkoutOptions("bookmark", r, nil)
		}
		if a.modal == nil || !strings.Contains(a.modal.title, r.Display()) {
			t.Fatalf("tab %d does not allow checkout", tab)
		}
		a.closeMenu()
		a.resetWorkingCopy()
		if a.modal == nil || a.modal.rows[0].title != "Abort" {
			t.Fatalf("tab %d does not allow reset", tab)
		}
		a.closeMenu()
		a.refsShown[0].Conflict = true
		a.checkoutBookmark()
		if a.modal != nil {
			t.Fatal("conflicted reference allowed checkout")
		}
	}
	a.focus = changes
	b := a.newFileBrowser(changes, "No files")
	b.revision = a.changesShown[0]
	b.entries = []jj.File{{Path: "one", Status: "M"}, {Path: "two", Status: "M"}}
	b.render()
	a.revisionFiles[changes] = b
	a.revisionFileAction("restore")
	if a.modal == nil || !strings.Contains(a.modal.rows[3].title, "1 selected files") {
		t.Fatal("file restore did not use the selected file without marks")
	}
	a.closeMenu()
	b.marked["one"], b.marked["two"] = true, true
	a.revisionFileAction("restore")
	if a.modal == nil || !strings.Contains(a.modal.rows[3].title, "2 selected files") {
		t.Fatal("file restore did not prefer marked files")
	}
}

func TestCancelActionKeys(t *testing.T) {
	a := &app{
		screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(),
		runner: jj.Runner{Control: &jj.CommandControl{}}, working: true, busy: true,
	}
	for p := preview; p < global; p++ {
		a.views[p] = textView()
	}
	press := func() { a.keys(tcell.NewEventKey(tcell.KeyCtrlC, 0, 0)) }
	press()
	if !a.runner.Control.Cancelled() || a.quitting || !strings.Contains(a.message, "Cancellation requested") {
		t.Fatal("Ctrl+C must cancel, not quit")
	}
	press()
	if a.modal == nil || a.modal.title != "Force stop running action?" || a.modal.rows[0].title != "Keep waiting" || a.modal.view.GetCurrentItem() != 0 {
		t.Fatal("force stop must require confirmation with safe default")
	}
	a.closeMenu()
	a.runner.Control.Reset()
	a.quit()
	if a.quitting || a.modal == nil || a.modal.title != "Quit while a command is running?" {
		t.Fatal("quit must offer cancellation")
	}
	pick := a.modal.rows[1].pick
	a.closeMenu()
	pick()
	if !a.quitting || !a.runner.Control.Cancelled() {
		t.Fatal("confirmed quit must cancel action")
	}
	if !strings.Contains(a.footerText(), "Cancel: [aqua]Ctrl+C") {
		t.Fatal("busy footer must expose cancellation")
	}
}

func TestSnapshotDiagnosticsStatus(t *testing.T) {
	a := &app{statusView: textView().SetDynamicColors(true), height: 30}
	a.statusText = "0 added"
	a.snapshot.Diagnostics = "Warning: skipped [file]\nHint: adjust snapshot limit"
	a.renderText(status)
	text := a.statusView.GetText(true)
	if !strings.HasPrefix(text, "Snapshot warning\nWarning: skipped [file]") || !strings.Contains(text, "Hint:") {
		t.Fatalf("warning: %q", text)
	}
	if a.sideSizes().status <= 4 {
		t.Fatal("diagnostics must expand Status")
	}
	a.snapshot.SnapshotFailed = true
	a.renderText(status)
	if !strings.Contains(a.statusView.GetText(false), "[red::b]Snapshot failed") {
		t.Fatal("failure must be red and visible first")
	}
	a.snapshot = jj.Snapshot{}
	a.renderText(status)
	if a.statusView.GetText(true) != "0 added" || a.sideSizes().status != 4 {
		t.Fatal("successful recovery must clear diagnostics")
	}
}

func TestSnapshotSizeSummary(t *testing.T) {
	line := "  test.bin: 5.0MiB (5242880 bytes); the maximum size allowed is 1.0MiB (1048576 bytes)\n"
	snapshot := jj.Snapshot{Diagnostics: "Warning: Refused to snapshot some files:\n" + line + "Hint: long instructions"}
	if got := snapshotSizeSummary(snapshot); got != "1 file exceeds the current snapshot limit of 1 MiB" {
		t.Fatal(got)
	}
	snapshot.Diagnostics += "\n" + line
	if got := snapshotSizeSummary(snapshot); got != "2 files exceed the current snapshot limit of 1 MiB" {
		t.Fatal(got)
	}
	a := &app{statusView: textView().SetDynamicColors(true), snapshot: snapshot, statusText: "0 added\n0 copied", height: 30}
	a.renderText(status)
	if strings.Contains(a.statusView.GetText(true), "Hint:") || strings.Contains(a.statusView.GetText(true), "test.bin") || a.sideSizes().status != 5 {
		t.Fatal("size warning must stay compact")
	}
	snapshot.SnapshotFailed = true
	if snapshotSizeSummary(snapshot) != "" {
		t.Fatal("must not hide failures behind size summary")
	}
}

func TestSingleLineBordersEverywhere(t *testing.T) {
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(40, 12)
	for _, view := range []panel{listView(false), textView(), tview.NewInputField(), tview.NewFlex()} {
		for _, active := range []bool{false, true} {
			stylePanel(view, "Pane", active, false)
			view.SetRect(0, 0, 40, 12)
			if active {
				view.Focus(func(tview.Primitive) {})
			} else {
				view.Blur()
			}
			view.Draw(screen)
			for pos, want := range map[[2]int]rune{{0, 0}: '╭', {39, 0}: '╮', {0, 11}: '╰', {39, 11}: '╯', {0, 5}: '│', {20, 11}: '─'} {
				if got, _, _, _ := screen.GetContent(pos[0], pos[1]); got != want {
					t.Fatalf("%T active=%v border at %v = %q, want %q", view, active, pos, got, want)
				}
			}
		}
	}
}

func TestCustomLegacyAndPromptedCommandsTogether(t *testing.T) {
	settings, err := config.Parse([]byte(`[[commands]]
label = "DiffReview"
scope = "global"
mode = "log"
argv = ["review", "--base", "{diff_base}", "--head", "{diff_head}"]
[[commands]]
label = "Restore"
argv = ["jj", "restore", "--from", "{from}", "--into", "@"]
inputs = [{name = "from", title = "From bookmark", type = "bookmark"}]
[[commands]]
label = "Mixed"
argv = ["review", "{diff_base}", "{diff_head}", "{path}", "literal"]
inputs = [{name = "path", title = "File", type = "file"}]
`))
	if err != nil {
		t.Fatal(err)
	}
	revision := jj.Change{ID: "selected", Change: "change", Parents: []string{"parent"}}
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: changes, source: changes, log: revisionListView(), changesShown: []jj.Change{revision}, commands: settings.Commands}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.log.AddItem("revision", "", 0, nil)
	a.views[changes] = a.log
	a.bindings = a.defaultBindings()
	for _, nested := range []bool{false, true} {
		if nested {
			a.revisionFiles[changes] = &fileBrowser{revision: revision, list: listView(false)}
		}
		if args, ok := a.customArgs(settings.Commands[0]); !ok || !slices.Equal(args, []string{"review", "--base", "parent", "--head", "selected"}) {
			t.Fatalf("legacy nested=%v: %q %v", nested, args, ok)
		}
		if args, ok := a.customArgs(settings.Commands[1]); !ok || !slices.Equal(args, []string{"jj", "restore", "--from", "{from}", "--into", "@"}) {
			t.Fatalf("partial inputs nested=%v: %q %v", nested, args, ok)
		}
		if args, ok := a.customArgs(settings.Commands[2]); !ok || !slices.Equal(args, []string{"review", "parent", "selected", "{path}", "literal"}) {
			t.Fatalf("mixed nested=%v: %q %v", nested, args, ok)
		}
		if a.keys(tcell.NewEventKey(tcell.KeyRune, 'x', 0)) != nil || a.modal == nil || len(a.modal.shown) != 3 {
			t.Fatalf("legacy and prompted commands must appear together, nested=%v", nested)
		}
		a.closeMenu()
	}
}

func TestListNavigationAndRangeSelection(t *testing.T) {
	for _, p := range []pane{changes, bookmarks, files, revisionBrowser} {
		t.Run(fmt.Sprint(p), func(t *testing.T) {
			a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), previewView: textView(), busy: true, focus: p, source: p}
			for i := range a.views {
				a.views[i] = listView(false)
			}
			var list *styledList
			var marks *map[string]bool
			var browser *fileBrowser
			ids := []string{"one", "two", "three", "four", "five", "six"}
			if p == files || p == revisionBrowser {
				if p == revisionBrowser {
					a.focus, a.source = changes, changes
				}
				browser = a.newFileBrowser(a.focus, "No files")
				browser.root = false
				for _, id := range ids {
					browser.entries = append(browser.entries, jj.File{Path: id, Status: "M"})
				}
				browser.render()
				if p == files {
					a.workingFiles = browser
				} else {
					a.revisionFiles[changes] = browser
				}
				list, marks = browser.list, &browser.marked
				ids = ids[:0]
				for _, row := range browser.rows {
					ids = append(ids, row.path)
				}
			} else {
				var entries []jj.Change
				for _, id := range ids {
					entries = append(entries, jj.Change{ID: id, Change: id, Description: id})
				}
				if p == bookmarks {
					a.refHistory = &changeHistory{list: revisionListView(), entries: entries}
					a.renderBookmarkHistory()
				} else {
					a.log = revisionListView()
					a.views[changes] = a.log
					a.snapshot.Changes = entries
					a.renderChanges()
				}
				list, _ = a.revisionList(p)
				marks = a.revisionMarks(p)
			}
			list.SetBorder(true)
			list.SetRect(0, 0, 60, 5)
			a.bindings = a.defaultBindings()
			press := func(key tcell.Key, r rune) {
				t.Helper()
				e := tcell.NewEventKey(key, r, 0)
				if remaining := a.keys(e); remaining != nil {
					list.InputHandler()(remaining, func(tview.Primitive) {})
				}
			}
			assertMarks := func(want ...int) {
				t.Helper()
				if len(*marks) != len(want) {
					t.Fatalf("marks = %v; want rows %v", *marks, want)
				}
				for _, row := range want {
					if !(*marks)[ids[row]] {
						t.Fatalf("missing marked row %d: %v", row, *marks)
					}
				}
			}
			press(tcell.KeyRune, '.')
			if list.GetCurrentItem() != 3 {
				t.Fatal("next page did not use native list page size")
			}
			press(tcell.KeyRune, ',')
			if list.GetCurrentItem() != 0 {
				t.Fatal("previous page did not use native list page size")
			}
			press(tcell.KeyRune, '>')
			if list.GetCurrentItem() != 5 {
				t.Fatal("bottom did not select last row")
			}
			press(tcell.KeyRune, ' ')
			press(tcell.KeyRune, '<')
			press(tcell.KeyDown, 0)
			press(tcell.KeyRune, 'v')
			assertMarks(1, 5)
			press(tcell.KeyRune, 'j')
			press(tcell.KeyDown, 0)
			assertMarks(1, 2, 3, 5)
			press(tcell.KeyUp, 0)
			assertMarks(1, 2, 5)
			press(tcell.KeyPgDn, 0)
			assertMarks(1, 2, 3, 4, 5)
			press(tcell.KeyPgUp, 0)
			assertMarks(1, 2, 5)
			press(tcell.KeyHome, 0)
			assertMarks(0, 1, 5)
			press(tcell.KeyEnd, 0)
			assertMarks(1, 2, 3, 4, 5)
			press(tcell.KeyRune, 'k')
			assertMarks(1, 2, 3, 4, 5)
			press(tcell.KeyRune, '<')
			assertMarks(0, 1, 5)
			press(tcell.KeyRune, '.')
			assertMarks(1, 2, 3, 5)
			press(tcell.KeyRune, ',')
			assertMarks(0, 1, 5)
			press(tcell.KeyRune, '.')
			assertMarks(1, 2, 3, 5)
			if !strings.Contains(a.footerText(), "End range") {
				t.Fatal("range mode not shown in footer")
			}
			screen := tcell.NewSimulationScreen("")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(60, 20)
			list.SetRect(0, 0, 60, 20)
			list.Draw(screen)
			_, y, _, _ := list.GetInnerRect()
			if list.secondary {
				y += 2
			} else {
				y++
			}
			_, _, style, _ := screen.GetContent(50, y)
			_, bg, attrs := style.Decompose()
			if bg != tcell.PaletteColor(234) || attrs&tcell.AttrReverse != 0 {
				t.Fatalf("marked range lost background-only styling: %v", style)
			}
			press(tcell.KeyEsc, 0)
			if a.rangeList != nil {
				t.Fatal("Esc did not stop range mode")
			}
			assertMarks(1, 2, 3, 5)
			press(tcell.KeyRune, 'v')
			press(tcell.KeyRune, 'v')
			if a.rangeList != nil {
				t.Fatal("v did not toggle range mode off")
			}
			press(tcell.KeyRune, 'v')
			if browser != nil {
				browser.render()
			} else if p == bookmarks {
				a.renderBookmarkHistory()
			} else {
				a.renderChanges()
			}
			press(tcell.KeyRune, '.')
			if a.rangeList != nil {
				t.Fatal("rebuilding identical rows retained stale range state")
			}
			assertMarks(1, 2, 3, 5)
			if browser == nil {
				list.AddItem(loadMoreHistoryLabel, "", 0, nil)
				press(tcell.KeyRune, '>')
				press(tcell.KeyRune, 'v')
				if a.rangeList != nil {
					t.Fatal("history sentinel started a range")
				}
				list.SetCurrentItem(4)
				press(tcell.KeyRune, 'v')
				press(tcell.KeyRune, '>')
				if list.GetCurrentItem() != 5 {
					t.Fatal("range cursor reached history sentinel")
				}
			}
			press(tcell.KeyRune, 'v')
			if a.rangeList == nil {
				press(tcell.KeyRune, 'v')
			}
			press(tcell.KeyRune, ' ')
			if a.rangeList != nil {
				t.Fatal("manual marking retained the old range snapshot")
			}
			list.SetCurrentItem(0)
			press(tcell.KeyRune, 'v')
			a.openOverlayMenu("Actions", []item{{title: "one"}, {title: "two"}, {title: "three"}, {title: "four"}})
			a.modal.view.SetRect(0, 0, 60, 4)
			if a.rangeList != nil {
				t.Fatal("opening a menu retained range state")
			}
			for _, step := range []struct {
				key rune
				row int
			}{{'.', 2}, {',', 0}, {'>', 3}, {'<', 0}, {'v', 0}} {
				a.keys(tcell.NewEventKey(tcell.KeyRune, step.key, 0))
				if a.modal.view.GetCurrentItem() != step.row || a.rangeList != nil {
					t.Fatalf("menu key %q: row = %d", step.key, a.modal.view.GetCurrentItem())
				}
			}
		})
	}
}

func TestFoldQueuedDuringPreview(t *testing.T) {
	for _, changed := range []string{"selection", "focus", "scope", "refresh", "workspace", "modal", "input", "quitting"} {
		t.Run(changed, func(t *testing.T) {
			a := &app{focus: changes, source: changes, working: true, loadingPreview: true, footer: textView(), previewView: textView(), log: revisionListView()}
			for p := range a.views {
				a.views[p] = listView(false)
			}
			a.views[changes] = a.log
			a.snapshot.Changes = []jj.Change{{ID: "tip", Change: "tip"}, {ID: "other", Change: "other"}}
			a.renderChanges()
			a.bindings = a.defaultBindings()
			a.keys(tcell.NewEventKey(tcell.KeyLeft, 0, 0))
			if a.afterRead == nil || strings.Contains(a.message, "Wait for") {
				t.Fatal("Left was rejected instead of queued")
			}
			switch changed {
			case "selection":
				a.log.SetCurrentItem(1)
			case "focus":
				a.focus = files
			case "scope":
				a.revisionFiles[changes] = a.newFileBrowser(changes, "No files")
			case "refresh":
				a.distanceGeneration++
			case "workspace":
				a.runner.Root = "other"
			case "modal":
				a.modal = &menu{}
			case "input":
				a.input = tview.NewInputField()
			case "quitting":
				a.quitting = true
			}
			a.working, a.loadingPreview = false, false
			message := a.message
			a.afterRead()
			if a.working || a.message != message {
				t.Fatal("queued fold ran after its context changed")
			}
		})
	}
}

func TestFoldRunsAfterPreviewAndClearsWorkingFooter(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "config.toml"))
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[user]\nname='Test'\nemail='test@example.invalid'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("jj", "git", "init", filepath.Join(dir, "repo")).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	runner, err := jj.Open(filepath.Join(dir, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if result := runner.JJ(false, false, "new", "-m", "fold test"); result.Err != nil {
			t.Fatal(result.Stderr)
		}
	}
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	a := &app{runner: runner, snapshot: snapshot, focus: changes, source: changes, screen: tview.NewApplication().SetScreen(tcell.NewSimulationScreen("")), footer: textView(), previewView: textView(), log: revisionListView()}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.views[changes], a.views[preview] = a.log, a.previewView
	a.renderChanges()
	a.bindings = a.defaultBindings()
	a.screen.SetRoot(a.log, true)
	finished := make(chan error, 1)
	go func() { finished <- a.screen.Run() }()
	defer func() {
		a.screen.Stop()
		if err := <-finished; err != nil {
			t.Error(err)
		}
	}()
	a.screen.QueueUpdateDraw(func() {
		a.requestPreview()
		a.keys(tcell.NewEventKey(tcell.KeyLeft, 0, 0))
		if a.afterRead == nil {
			t.Error("Left was not queued during the actual preview")
		}
	})
	deadline := time.Now().Add(5 * time.Second)
	for {
		done := false
		a.screen.QueueUpdateDraw(func() {
			done = !a.working && !a.loadingPreview
			if done {
				if a.foldedAt != snapshot.Working().ID || a.foldedCount == 0 {
					t.Error("single Left press did not fold after preview completion")
				}
				if strings.Contains(a.footer.GetText(true), "Working") {
					t.Error("completed background work left a stale Working footer")
				}
			}
		})
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("queued fold timed out")
		}
		time.Sleep(time.Millisecond)
	}
	completed := make(chan struct{})
	a.screen.QueueUpdateDraw(func() {
		a.background(func() func() {
			return func() { close(completed) }
		})
		a.titles()
		if !strings.Contains(a.footer.GetText(true), "Reading repository") {
			t.Error("background work did not show its operation")
		}
	})
	<-completed
	a.screen.QueueUpdateDraw(func() {
		if strings.Contains(a.footer.GetText(true), "Reading repository") {
			t.Error("background completion left its operation in the footer")
		}
	})
}

func TestSharedDeferredActions(t *testing.T) {
	newApp := func() *app {
		a := &app{focus: changes, source: changes, working: true, footer: textView(), workLabel: "Loading preview"}
		for p := range a.views {
			a.views[p] = listView(false)
		}
		list := a.views[changes].(*styledList)
		list.AddItem("first", "", 0, nil).AddItem("second", "", 0, nil)
		return a
	}
	t.Run("latest request and cancel", func(t *testing.T) {
		a := newApp()
		runs := ""
		a.deferAction("First action", nil, func() { runs += "first" })
		a.deferAction("Second action", nil, func() { runs += "second" })
		footer := a.footer.GetText(true)
		if !strings.Contains(footer, "Queued: Second action") || !strings.Contains(footer, "Replaced queued First action") {
			t.Fatalf("missing queue feedback: %s", footer)
		}
		a.working = false
		a.runPendingAction()
		if runs != "second" || a.afterRead != nil || a.pendingLabel != "" {
			t.Fatal("did not run only the latest explicit action")
		}
		a.working = true
		a.deferAction("Cancelled action", nil, func() { runs += "cancelled" })
		a.keys(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
		a.working = false
		a.runPendingAction()
		if runs != "second" || !strings.Contains(a.footer.GetText(true), "Queued action cancelled") {
			t.Fatal("Esc did not cancel visibly")
		}
	})
	t.Run("selection change cancels", func(t *testing.T) {
		a := newApp()
		ran := false
		a.deferAction("Open files", nil, func() { ran = true })
		e := a.keys(tcell.NewEventKey(tcell.KeyRune, 'j', 0))
		if e == nil {
			t.Fatal("queued action swallowed navigation")
		}
		a.view(changes).InputHandler()(e, func(tview.Primitive) {})
		a.working = false
		a.runPendingAction()
		a.titles()
		if ran || !strings.Contains(a.footer.GetText(true), "context changed") {
			t.Fatal("changed target was not cancelled visibly")
		}
	})
	t.Run("mutations block with priority feedback", func(t *testing.T) {
		a := newApp()
		a.busy, a.workLabel, a.footerWidth = true, "Running command", 100
		if !a.deferAction("Abandon change", nil, func() { t.Error("blocked mutation replayed") }) || a.afterRead != nil {
			t.Fatal("running mutation allowed a deferred action")
		}
		if !strings.Contains(a.footer.GetText(true), "Not queued: Abandon change") {
			t.Fatalf("blocked feedback truncated: %s", a.footer.GetText(true))
		}
	})
	t.Run("new deferred action from completion", func(t *testing.T) {
		a := newApp()
		ran := false
		a.deferAction("First", nil, func() {
			a.working = true
			a.deferAction("Second", nil, func() { ran = true })
		})
		a.working = false
		a.runPendingAction()
		if a.pendingLabel != "Second" {
			t.Fatal("completion discarded newer action")
		}
		a.working = false
		a.runPendingAction()
		if !ran {
			t.Fatal("newer action did not run")
		}
	})
}

func TestTrackedBadgeSelectedContrast(t *testing.T) {
	for _, distance := range []int{0, 3} {
		a := &app{refs: listView(false), snapshot: jj.Snapshot{Bookmarks: []jj.Ref{
			{Name: "topic", Target: "base"},
			{Name: "topic", Remote: "origin", Target: "base", Tracked: true},
		}}, bookmarkDistances: [2]map[string]jj.RefDistance{{"base": {Behind: distance}}}}
		a.renderRefs()
		a.refs.SetSelectedStyle(selectionStyle(true))
		a.refs.SetBorder(false)
		a.refs.SetRect(0, 0, 60, 3)
		screen := tcell.NewSimulationScreen("")
		if err := screen.Init(); err != nil {
			t.Fatal(err)
		}
		screen.SetSize(60, 3)
		a.refs.Draw(screen)
		_, _, style, _ := screen.GetContent(7, 0)
		fg, bg, attrs := style.Decompose()
		_, _, distanceStyle, _ := screen.GetContent(15, 0)
		_, _, closingStyle, _ := screen.GetContent(18, 0)
		screen.Fini()
		if fg != tcell.ColorYellow || bg != tcell.PaletteColor(238) || attrs&tcell.AttrReverse != 0 || attrs&tcell.AttrDim == 0 {
			t.Fatalf("distance %d: selected tracked badge style = %v", distance, style)
		}
		if distance != 0 {
			fg, _, attrs = distanceStyle.Decompose()
			if fg != tcell.ColorAqua || attrs&tcell.AttrDim != 0 {
				t.Fatalf("distance count style = %v", distanceStyle)
			}
			fg, _, attrs = closingStyle.Decompose()
			if fg != tcell.ColorYellow || attrs&tcell.AttrDim == 0 {
				t.Fatalf("closing bracket style = %v", closingStyle)
			}
		}
	}
}
