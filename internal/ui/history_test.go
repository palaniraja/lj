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

	"lj/internal/jj"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestRepositoryHistoryTabs(t *testing.T) {
	a := &app{
		screen: tview.NewApplication(), footer: textView(), previewView: textView(), statusView: textView(),
		body: tview.NewFlex(), left: tview.NewFlex(), right: tview.NewFlex(),
		refs: listView(false), log: revisionListView(), journal: listView(false), busy: true, source: changes,
	}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
	a.bindings = a.defaultBindings()
	a.log.AddItem("first", "", 0, nil).AddItem("second", "", 0, nil)
	a.log.SetCurrentItem(1)
	a.filters[changes] = "second"
	a.journal.AddItem("command", "", 0, nil)
	for _, p := range []pane{changes, history} {
		a.setFocus(p)
		original := a.view(p)
		if a.keys(tcell.NewEventKey(tcell.KeyRune, ']', 0)) != nil {
			t.Fatal("next tab not handled")
		}
		log := a.nativeLog(p)
		var widget tview.Primitive = log.view
		scope := nativeHistory
		if p == changes {
			widget, scope = log.list, operationHistory
		}
		if log == nil || a.view(p) != widget || a.screen.GetFocus() != widget || a.bindingScope() != scope {
			t.Fatalf("pane %d did not focus its native history tab", p)
		}
		log.text = ansiMarkup("\x1b[35m○ first\x1b[0m\n│ second\n")
		a.renderText(p)
		a.setFilter(p, "second")
		if log.query != "second" || p == history && !strings.Contains(log.view.GetText(true), "○ first") {
			t.Fatal("native graph search removed graph rows")
		}
		for _, key := range []rune{'d', 'S', 'e', ' ', 'i'} {
			if a.keys(tcell.NewEventKey(tcell.KeyRune, key, 0)) == nil {
				t.Fatalf("native history consumed revision/command action %q", key)
			}
		}
		if a.keys(tcell.NewEventKey(tcell.KeyRune, '[', 0)) != nil || a.view(p) != original || a.screen.GetFocus() != original {
			t.Fatalf("pane %d did not restore its original tab", p)
		}
	}
	if a.log.GetCurrentItem() != 1 || a.filters[changes] != "second" || a.journal.GetItemCount() != 1 {
		t.Fatal("tab switch changed original list state")
	}
	a.focus = changes
	a.operationLog.active = true
	a.snapshot.Changes = []jj.Change{{ID: "working", Change: "working", Working: true}}
	a.jumpToWorkingCopy()
	if a.operationLog.active || a.view(changes) != a.log {
		t.Fatal("jump to @ did not restore Changes tab")
	}
}

func historyTestApp(t *testing.T, runner jj.Runner, snapshot jj.Snapshot) (*app, tcell.SimulationScreen, func(func())) {
	t.Helper()
	screen := tcell.NewSimulationScreen("")
	a := &app{runner: runner, snapshot: snapshot, focus: changes, source: changes, screen: tview.NewApplication().SetScreen(screen), pages: tview.NewPages(), footer: textView(), previewView: textView().SetDynamicColors(true), body: tview.NewFlex(), left: tview.NewFlex(), right: tview.NewFlex(), refs: listView(false), log: revisionListView(), journal: listView(false), statusView: textView()}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
	a.bindings = a.defaultBindings()
	a.screen.SetRoot(a.body, true)
	finished := make(chan error, 1)
	go func() { finished <- a.screen.Run() }()
	t.Cleanup(func() {
		a.screen.Stop()
		if err := <-finished; err != nil {
			t.Error(err)
		}
	})
	run := func(action func()) {
		t.Helper()
		a.screen.QueueUpdateDraw(action)
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			idle := false
			a.screen.QueueUpdateDraw(func() { idle = !a.busy && !a.working && !a.loadingPreview && a.afterRead == nil })
			if idle {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("history or preview did not finish")
	}
	return a, screen, run
}

func historyTestRepo(t *testing.T) (jj.Runner, func(...string)) {
	t.Helper()
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "config.toml"))
	t.Setenv("JJ_USER", "Test")
	t.Setenv("JJ_EMAIL", "test@example.invalid")
	repo := filepath.Join(dir, "repo")
	if out, err := exec.Command("jj", "git", "init", repo).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	runner, err := jj.Open(repo)
	if err != nil {
		t.Fatal(err)
	}
	cmd := func(args ...string) {
		t.Helper()
		if r := runner.JJ(false, false, args...); r.Err != nil {
			t.Fatalf("%v: %s", args, r.Stderr)
		}
	}
	return runner, cmd
}

func TestFilteredHistoryLoadsFullPatch(t *testing.T) {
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
	const target = " spaced file.txt"
	for i, label := range []string{"first", "second", "unrelated", "latest"} {
		if i > 0 {
			if out, err := exec.Command("jj", "-R", repo, "new").CombinedOutput(); err != nil {
				t.Fatalf("new: %v %s", err, out)
			}
		}
		for _, path := range []string{" a", target, "other.txt"} {
			if label == "unrelated" && path != "other.txt" {
				continue
			}
			if err := os.WriteFile(filepath.Join(repo, path), []byte(label+" "+path+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	runner, err := jj.Open(repo)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, _, err := runner.Snapshot()
	if err != nil || len(snapshot.Changes) < 4 {
		t.Fatalf("expected four revisions: %v", err)
	}
	for _, tc := range []struct {
		name     string
		origin   pane
		revision int
		want     []int
	}{
		{"WorkingCopy", files, 0, []int{0, 2, 3}},
		{"ChangesDetail", changes, 2, []int{2, 3}},
		{"BookmarkFullTree", bookmarks, 1, []int{2, 3}},
		{"PathFilter", changes, 0, []int{0, 2, 3}},
		{"ReviewChanges", changes, 0, nil},
		{"ReviewBookmarkHistory", bookmarks, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, screen, run := historyTestApp(t, runner, snapshot)
			changeset := snapshot.Changes
			rev := changeset[tc.revision]
			owner := changes
			if tc.origin == bookmarks {
				owner = bookmarks
			}
			if strings.HasPrefix(tc.name, "Review") {
				run(func() {
					screen.SetSize(120, 40)
					a.zoomed = true
					if owner == bookmarks {
						a.showBookmarkHistory(jj.Ref{Name: "main", Target: rev.ID}, changeset)
					} else {
						a.renderChanges()
						a.setFocus(changes)
					}
					a.keys(tcell.NewEventKey(tcell.KeyRune, 'p', 0))
				})
				run(func() {
					if a.focus != preview || a.screen.GetFocus() != a.previewView || a.body.GetItemCount() != 2 || a.body.GetItem(0) != a.view(owner) || a.body.GetItem(1) != a.previewView || a.historyFilter(owner) != nil || a.diff || len(a.previewFiles) != 3 {
						t.Error("p did not open a temporary full patch with Preview focused")
					}
					a.keys(tcell.NewEventKey(tcell.KeyTAB, 0, 0))
					if a.focus != owner {
						t.Error("Tab did not return to revision list")
					}
					a.view(owner).InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, 0), nil)
				})
				run(func() {
					if !strings.Contains(a.previewView.GetText(true), "+unrelated other.txt") {
						t.Error("review did not follow revision selection")
					}
					if owner == changes {
						a.keys(tcell.NewEventKey(tcell.KeyTAB, 0, 0))
						if a.focus != preview {
							t.Error("Tab did not focus Preview")
						}
					}
					a.keys(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
					if a.focus != owner || a.changeInPane(owner).ID != changeset[1].ID || a.body.GetItemCount() != 1 || !a.zoomed || a.diff {
						t.Error("Esc lost revision, layout or summary preference")
					}
				})
				return
			}
			pathFilter := tc.name == "PathFilter"
			var browser *fileBrowser
			var previous *commitFilter
			run(func() {
				screen.SetSize(120, 40)
				a.focus, a.source = tc.origin, tc.origin
				if pathFilter {
					a.applyCommitFilter(changes, &commitFilter{kind: "Path", value: target}, func() bool { return true })
					return
				}
				switch tc.origin {
				case files:
					a.runner.HistoryLimit = 2
					a.workingFiles.entries = snapshot.Files
					a.workingFiles.render()
					a.setFocus(files)
				case changes:
					a.foldedAt, a.foldedCount, a.foldedChanges = changeset[0].ID, 1, []jj.Change{changeset[0], rev, changeset[3]}
					a.renderChanges()
					a.log.SetCurrentItem(1)
					a.openRevisionFiles()
				case bookmarks:
					previous = &commitFilter{kind: "Path", value: "other.txt", entries: changeset}
					a.refHistory = &changeHistory{list: revisionListView(), entries: changeset, filter: previous}
					a.renderBookmarkHistory()
					a.refHistory.list.SetCurrentItem(1)
					a.loadRevisionFiles(rev, true)
				}
			})
			key := func(r rune) { a.keys(tcell.NewEventKey(tcell.KeyRune, r, 0)) }
			if !pathFilter {
				run(func() {
					browser = a.browser(tc.origin)
					if browser == nil {
						return
					}
					if tc.origin == files {
						browser.list.SetCurrentItem(0)
						key('H')
						if a.working || !strings.Contains(a.message, "Select a file") {
							t.Error("directory must not query history")
						}
					}
					browser.marked["other.txt"] = true
					*a.revisionMarks(owner) = map[string]bool{rev.ID: true}
					browser.list.SetCurrentItem(len(browser.rows) - 2)
					a.requestPreview()
				})
				if browser == nil {
					t.Fatal("revision browser did not load")
				}
				if tc.origin == files {
					run(func() {
						browser.list.SetCurrentItem(0)
						key('p')
					})
					run(func() {
						if a.focus != preview || len(a.previewFiles) != 3 || a.textSelection[preview].cursor != a.previewFiles[0] {
							t.Error("All changes should open the full patch at its first file")
						}
						a.keys(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
						if row, ok := browser.row(); !ok || row.path != "." || a.focus != files {
							t.Error("Esc lost the tree root")
						}
						browser.list.SetCurrentItem(2)
						a.requestPreview()
					})
					run(func() {
						key('H')
						browser.list.SetCurrentItem(1)
					})
					run(func() {
						if a.focus != files || a.commitFilter != nil {
							t.Error("stale file history opened")
						}
						browser.list.SetCurrentItem(2)
						a.requestPreview()
					})
				}
				run(func() { a.entries = nil; key('p') })
				run(func() {
					if a.focus != preview || a.body.GetItem(0) != browser.list || a.body.GetItem(1) != a.previewView {
						t.Error("file review lost the source browser or Preview")
					}
					if browser.tree {
						if !strings.Contains(a.message, "No patch for "+target) {
							t.Errorf("unchanged tree file: %q", a.message)
						}
					} else if len(a.previewFiles) != 3 || a.textSelection[preview].cursor != a.previewFiles[1] {
						t.Errorf("review did not start on highlighted file: %s", a.previewView.GetText(true))
					} else {
						key('n')
						if a.textSelection[preview].cursor != a.previewFiles[2] {
							t.Error("n did not advance")
						}
						key('p')
						if a.textSelection[preview].cursor != a.previewFiles[1] {
							t.Error("p did not go back")
						}
					}
					a.keys(tcell.NewEventKey(tcell.KeyTAB, 0, 0))
					browser.list.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, 0), nil)
					if len(a.previewFiles) == 0 || a.textSelection[preview].cursor != a.previewFiles[len(a.previewFiles)-1] || len(a.entries) != 1 {
						t.Error("review did not follow the file cursor using the loaded patch")
					}
					browser.list.InputHandler()(tcell.NewEventKey(tcell.KeyUp, 0, 0), nil)
					a.keys(tcell.NewEventKey(tcell.KeyTAB, 0, 0))
					a.keys(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
				})
				run(func() {
					file, _ := browser.file()
					if a.reviewList != nil || a.focus != tc.origin || a.screen.GetFocus() != browser.list || file.Path != target || !browser.marked["other.txt"] || strings.Contains(a.previewView.GetText(true), "diff --git a/other.txt") {
						t.Error("Esc failed to restore single-file preview, focus and marks")
					}
					a.entries = nil
					key('H')
				})
				if tc.origin == files {
					run(func() {
						if len(a.entries) != 2 || len(a.historyEntries(changes)) != 2 {
							t.Errorf("expected one history query and one preview, got %d commands", len(a.entries))
						}
						key('L')
					})
				}
			}
			run(func() {
				list, shown := a.revisionList(owner)
				if a.diff || a.body.GetItemCount() != 2 || a.body.GetItem(0) != list || a.body.GetItem(1) != a.previewView {
					t.Error("expected temporary history split")
				}
				if len(shown) != len(tc.want) {
					t.Errorf("got %d matches, want %d: %s", len(shown), len(tc.want), a.message)
					return
				}
				for i, index := range tc.want {
					if shown[i].ID != changeset[index].ID {
						t.Errorf("wrong revision at row %d", i)
					}
				}
				for i := 1; i < len(shown); i++ {
					list.InputHandler()(tcell.NewEventKey(tcell.KeyDown, 0, 0), nil)
				}
			})
			run(func() {
				var rendered strings.Builder
				cells, _, _ := screen.GetContents()
				for _, cell := range cells {
					rendered.WriteString(string(cell.Runes))
				}
				if !strings.Contains(rendered.String(), "+first other.txt") {
					t.Errorf("missing full patch: %s", a.previewView.GetText(true))
				}
				if tc.origin != changes {
					a.setFocus(preview)
					if len(a.previewFiles) != 3 || len(a.previewHunks) != 3 {
						t.Errorf("expected three native files with one hunk each, got %v %v", a.previewFiles, a.previewHunks)
					} else {
						key('j')
						key('j')
						if a.textSelection[preview].cursor != a.previewHunks[1] {
							t.Error("j did not cross the file boundary")
						}
					}
				}
				a.keys(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
			})
			run(func() {
				if a.historyFilter(owner) != previous {
					t.Error("previous filter not restored")
				}
				if pathFilter {
					return
				}
				file, _ := browser.file()
				if a.focus != tc.origin || a.source != tc.origin || a.screen.GetFocus() != browser.list || file.Path != target || !browser.marked["other.txt"] || !(*a.revisionMarks(owner))[rev.ID] || a.selectedRevision().ID != rev.ID {
					t.Error("Esc lost selection, focus or marks")
				}
				if tc.origin == changes && (a.foldedCount != 1 || a.foldedAt != changeset[0].ID || len(a.changesShown) != 3 || a.change().ID != rev.ID) {
					t.Error("lost fold or selected revision")
				}
				text := a.previewView.GetText(true)
				if !strings.Contains(text, target) || strings.Contains(text, "+first other.txt") {
					t.Errorf("file preview not restored: %s", text)
				}
			})
		})
	}
}

func TestFilteredHistorySplitLayout(t *testing.T) {
	for _, owner := range []pane{changes, bookmarks} {
		for _, zoomed := range []bool{false, true} {
			t.Run(fmt.Sprintf("pane%d/zoom%t", owner, zoomed), func(t *testing.T) {
				a := &app{screen: tview.NewApplication(), focus: owner, source: owner, busy: true, zoomed: zoomed, footer: textView(), body: tview.NewFlex(), left: tview.NewFlex().SetDirection(tview.FlexRow), right: tview.NewFlex().SetDirection(tview.FlexRow), previewView: textView().SetDynamicColors(true), refs: listView(false), log: revisionListView(), journal: listView(false), statusView: textView()}
				a.workingFiles = a.newFileBrowser(files, "No files")
				a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
				entries := []jj.Change{{ID: "commit", Change: "change", Description: "matching change"}}
				a.snapshot.Changes = entries
				if owner == bookmarks {
					a.refHistory = &changeHistory{list: revisionListView(), entries: entries}
				}
				a.setCommitFilter(owner, &commitFilter{kind: "Path", value: "file.txt", entries: entries})
				if a.body.GetItemCount() != 2 || a.body.GetItem(0) != a.view(owner) || a.body.GetItem(1) != a.previewView {
					t.Fatal("filter must replace layout with history and preview")
				}
				if a.diff {
					t.Fatal("filter must not change normal preview preference")
				}
				screen := tcell.NewSimulationScreen("")
				if err := screen.Init(); err != nil {
					t.Fatal(err)
				}
				defer screen.Fini()
				screen.SetSize(120, 30)
				a.body.SetRect(0, 0, 120, 30)
				a.previewView.SetText("diff --git a/file.txt b/file.txt\n+matching patch")
				a.body.Draw(screen)
				lx, ly, lw, lh := a.view(owner).GetRect()
				rx, ry, rw, rh := a.previewView.GetRect()
				if lx != 0 || ly != 0 || lh != 30 || rx != lw || ry != 0 || rh != 30 || lw+rw != 120 {
					t.Fatalf("not full-height split: %d,%d %dx%d / %d,%d %dx%d", lx, ly, lw, lh, rx, ry, rw, rh)
				}
				var rendered strings.Builder
				for y := 0; y < 30; y++ {
					for x := 0; x < 120; x++ {
						ch, _, _, _ := screen.GetContent(x, y)
						rendered.WriteRune(ch)
					}
				}
				if !strings.Contains(rendered.String(), "matching patch") {
					t.Fatal("right pane patch not visible")
				}
				a.bindings = a.defaultBindings()
				prior := a.historyFilter(owner)
				a.keys(tcell.NewEventKey(tcell.KeyRune, 'p', 0))
				a.keys(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
				if a.historyFilter(owner) != prior || a.focus != owner {
					t.Fatal("leaving patch review cleared the existing history filter")
				}
				a.setFocus(preview)
				a.keys(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
				if a.historyFilter(owner) != nil || a.focus != owner || a.zoomed != zoomed {
					t.Fatal("Esc must clear filter, restore owner and preserve zoom preference")
				}
				if zoomed {
					if a.body.GetItemCount() != 1 {
						t.Fatal("previous zoomed layout not restored")
					}
				} else if a.body.GetItemCount() != 2 || a.body.GetItem(0) != a.left || a.body.GetItem(1) != a.right {
					t.Fatal("six-pane layout not restored")
				}
			})
		}
	}
}

func TestHistoryShowsFailedInternalRead(t *testing.T) {
	a := &app{journal: listView(false)}
	a.record(jj.Result{Args: []string{"jj", "log"}, Internal: true, Err: stale, Stderr: "example failure"})
	if got, _ := a.journal.GetItemText(0); got != "[red]failed or interrupted[-]  jj log" || !strings.Contains(a.entries[0].details, "example failure") {
		t.Fatalf("failed read is not visible: %q", got)
	}
}

func TestHistoryWrap(t *testing.T) {
	a := &app{journal: listView(false), journalWidth: 12}
	a.record(jj.Result{Label: "oldest"}, jj.Result{Label: "one two [red] three"}, jj.Result{Label: "newest"})
	if got := a.journal.GetItemCount(); got != 4 {
		t.Fatalf("got %d rows, want 4", got)
	}
	for i, want := range []string{"[green]ok[-]  newest", "[green]ok[aqua]  one two", "[aqua]" + tview.Escape("[red]") + " three", "[green]ok[-]  oldest"} {
		if got, _ := a.journal.GetItemText(i); got != want {
			t.Errorf("row %d = %q, want %q", i, got, want)
		}
	}
}

func TestHistoryRecordsCustomArgsWithoutOutput(t *testing.T) {
	a := &app{}
	result := a.runner.Custom("External tool", false, []string{"printf", "%s", "example output"})
	if result.Err != nil || result.Stdout != "example output" {
		t.Fatal(result)
	}
	if result.Duration <= 0 {
		t.Fatal("external command duration was not measured")
	}
	result.Duration = 1234 * time.Millisecond
	result.Stderr = "diagnostic output"
	a.record(result)
	if len(a.entries) != 1 || a.entries[0].details != "Exact argv (redacted): printf '%s' 'example output'\nElapsed: 1.234s" || a.entries[0].short != "ok 1.234s  printf '%s' 'example output'" {
		t.Fatal(a.entries)
	}
}

func TestHistoryFoldBoundaries(t *testing.T) {
	chain := []jj.Change{
		{ID: "head", Parents: []string{"one"}, Working: true},
		{ID: "one", Parents: []string{"two"}, Bookmarks: []string{"app"}},
		{ID: "two", Parents: []string{"boundary"}, Conflict: true},
		{ID: "boundary", Parents: []string{"root"}},
		{ID: "other", Parents: []string{"boundary"}},
		{ID: "root"},
	}
	ids, count := foldHistory(chain, "head")
	if count != 2 || !slices.Equal(ids, []string{"head", "boundary", "other", "root"}) {
		t.Fatalf("fold: %v, %d", ids, count)
	}
	for _, kind := range []string{"merge", "fork", "root", "missing"} {
		entries := slices.Clone(chain)
		switch kind {
		case "merge":
			entries[2].Parents = []string{"boundary", "root"}
		case "fork":
			entries = append(entries, jj.Change{ID: "branch", Parents: []string{"two"}})
		case "root":
			entries[2].Parents = nil
		case "missing":
			entries[1].Parents = []string{"not-loaded"}
		}
		ids, count := foldHistory(entries, "head")
		if count != 1 || !slices.Contains(ids, "two") || slices.Contains(ids, "one") {
			t.Errorf("%s: %v, %d", kind, ids, count)
		}
	}
}

func TestHistoryFoldInterveningLane(t *testing.T) {
	entries := []jj.Change{
		{ID: "wc", Parents: []string{"junction"}, Working: true},
		{ID: "branch", Parents: []string{"middle"}, Bookmarks: []string{"app"}},
		{ID: "middle", Parents: []string{"junction"}},
		{ID: "junction", Parents: []string{"root"}},
		{ID: "root"},
	}
	ids, count := foldHistory(entries, "wc")
	if count != 2 || !slices.Equal(ids, []string{"wc", "junction", "root"}) {
		t.Fatalf("fold from @: %v (%d)", ids, count)
	}
	entries[1].Parents = []string{"outside"}
	ids, count = foldHistory(entries, "wc")
	if count != 0 || len(ids) != len(entries) {
		t.Fatalf("unrelated lane must stay visible: %v (%d)", ids, count)
	}
	entries[1].Parents = []string{"middle", "outside"}
	_, count = foldHistory(entries, "wc")
	if count != 0 {
		t.Fatal("must not hide a merge connected outside the folded region")
	}
}

func TestHistoryFoldWorkingCopySiblingRepository(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "config.toml"))
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[user]\nname='Test'\nemail='test@example.invalid'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("jj", "git", "init", filepath.Join(dir, "repo"))
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("init: %v: %s", err, out)
	}
	runner, err := jj.Open(filepath.Join(dir, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		result := runner.JJ(false, false, args...)
		if result.Err != nil {
			t.Fatal(result.Stderr)
		}
	}
	run("bookmark", "create", "junction")
	run("new", "-m", "branch base")
	run("new", "-m", "branch middle")
	run("new", "-m", "branch tip")
	run("bookmark", "create", "side")
	run("new", "junction")
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	ids, count := foldHistory(snapshot.Changes, snapshot.Working().ID)
	if count != 3 {
		t.Fatalf("@ must fold side lane: %v (%d)", ids, count)
	}
	rows, err := jj.DecodeHistory(runner.HistoryGraph(ids))
	if err != nil || len(rows) < 2 || !rows[0].Working || !slices.Contains(rows[1].Bookmarks, "junction") {
		t.Fatalf("expected @ followed by junction: %+v, %v", rows, err)
	}
}

func TestLoadMoreHistory(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "jj.toml"))
	if err := os.WriteFile(filepath.Join(dir, "jj.toml"), []byte("[user]\nname='Test'\nemail='test@example.invalid'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("jj", "git", "init", filepath.Join(dir, "repo"))
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("init: %v: %s", err, out)
	}
	runner, err := jj.Open(filepath.Join(dir, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		if result := runner.JJ(false, false, "new", "-m", "matching history"); result.Err != nil {
			t.Fatal(result.Stderr)
		}
	}
	runner.HistoryLimit = 2
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"Changes", "Bookmark", "Filtered", "Local Search"} {
		t.Run(mode, func(t *testing.T) {
			a := &app{screen: tview.NewApplication().SetScreen(tcell.NewSimulationScreen("")), pages: tview.NewPages(), footer: textView(), previewView: textView(), log: revisionListView(), journal: listView(false), runner: runner, snapshot: snapshot, focus: changes, source: files, historyBatch: 2, markedChanges: map[string]bool{snapshot.Changes[1].ID: true}}
			for p := range a.views {
				a.views[p] = listView(false)
			}
			a.views[preview], a.views[changes] = a.previewView, a.log
			a.workingFiles = a.newFileBrowser(files, "No files")
			a.views[files] = a.workingFiles.list
			a.bindings = a.defaultBindings()
			if mode == "Bookmark" {
				a.refHistory = &changeHistory{ref: jj.Ref{Name: "test", Target: snapshot.Working().ID}, entries: snapshot.Changes, list: revisionListView(), historyLimit: 2}
				a.focus = bookmarks
				a.renderBookmarkHistory()
			} else {
				if mode == "Filtered" {
					entries, err := jj.DecodeHistory(runner.FilterHistory("", "Commit Contains", "matching"))
					if err != nil || len(entries) != 2 {
						t.Fatalf("filter: %d, %v", len(entries), err)
					}
					a.commitFilter = &commitFilter{kind: "Commit Contains", value: "matching", entries: entries, historyLimit: 2}
				}
				if mode == "Local Search" {
					a.filters[changes] = "matching"
				}
				a.renderChanges()
			}
			list := a.view(a.focus).(*styledList)
			if label, _ := list.GetItemText(list.GetItemCount() - 1); label != loadMoreHistoryLabel {
				t.Fatal("limited history must end with Load More")
			}
			list.SetCurrentItem(1)
			list.SetOffset(1, 0)
			selected := a.changeInPane(a.focus).ID
			beforeTargets := len(a.targetRows("", func(jj.Change) {}))
			a.screen.SetRoot(list, true).SetBeforeDrawFunc(func(screen tcell.Screen) bool {
				screen.SetSize(80, 4)
				list.SetRect(0, 0, 80, 4)
				return false
			})
			finished := make(chan error, 1)
			go func() { finished <- a.screen.Run() }()
			defer func() {
				a.screen.Stop()
				if err := <-finished; err != nil {
					t.Error(err)
				}
			}()
			for _, want := range []int{4, 6, 8, 10, 10} {
				offset := 0
				a.screen.QueueUpdateDraw(func() {
					offset, _ = list.GetOffset()
					event := tcell.NewEventKey(tcell.KeyRune, 'L', 0)
					if mode == "Changes" && want == 4 {
						list.SetCurrentItem(list.GetItemCount() - 1)
						list.SetOffset(list.GetCurrentItem(), 0)
						offset, _ = list.GetOffset()
						selected = ""
						event = tcell.NewEventKey(tcell.KeyEnter, 0, 0)
					}
					if a.keys(event) != nil {
						t.Error("Load More shortcut not handled")
					}
				})
				deadline := time.Now().Add(5 * time.Second)
				for {
					done := false
					a.screen.QueueUpdateDraw(func() {
						done = !a.working
						if done {
							count := len(a.historyEntries(a.focus))
							expected := want
							if mode == "Filtered" {
								expected = min(want, 8)
							}
							if selected == "" {
								selected = a.changeInPane(a.focus).ID
								if selected == "" {
									t.Error("Load More row must select a real revision after loading")
								}
							}
							if count != expected || a.changeInPane(a.focus).ID != selected {
								t.Errorf("loaded=%d want=%d selected=%s want=%s", count, expected, a.changeInPane(a.focus).ID, selected)
							}
							if got, _ := list.GetOffset(); got != offset {
								t.Errorf("scroll offset=%d want %d", got, offset)
							}
							if !a.markedChanges[snapshot.Changes[1].ID] {
								t.Error("load more cleared marks")
							}
						}
					})
					if done {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("load more timed out")
					}
					time.Sleep(time.Millisecond)
				}
			}
			a.screen.QueueUpdateDraw(func() {
				if a.canLoadMoreHistory(a.focus) {
					t.Error("exhausted history still offers Load More")
				}
				if label, _ := list.GetItemText(list.GetItemCount() - 1); label == loadMoreHistoryLabel {
					t.Error("exhausted history still has Load More row")
				}
				if !strings.HasPrefix(a.message, "No more") {
					t.Errorf("end-of-history message: %q", a.message)
				}
				if mode == "Changes" && len(a.targetRows("", func(jj.Change) {})) <= beforeTargets {
					t.Error("revision picker did not include newly loaded revisions")
				}
			})
		})
	}
}

func TestLoadMoreHistoryAffordance(t *testing.T) {
	a := &app{runner: jj.Runner{HistoryLimit: 2}, log: revisionListView(), markedChanges: map[string]bool{}}
	a.snapshot.Changes = []jj.Change{{ID: "one", Change: "first", Description: "first"}, {ID: "two", Change: "second", Description: "second"}}
	a.renderChanges()
	if len(a.changesShown) != 2 || a.log.GetItemCount() != 3 {
		t.Fatal("Load More must be a separate non-revision row")
	}
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	for _, width := range []int{60, 41} {
		screen.SetSize(width, 10)
		a.log.SetRect(0, 0, width, 10)
		a.log.Draw(screen)
		x, y, innerWidth, _ := a.log.GetInnerRect()
		var row strings.Builder
		for col := x; col < x+innerWidth; col++ {
			ch, _, _, _ := screen.GetContent(col, y+2)
			row.WriteRune(ch)
		}
		label := "...more (L)..."
		if got, want := strings.Index(row.String(), label), innerWidth/2-len(label)/2; got != want {
			t.Fatalf("Load More alignment at width %d: column %d, want %d", width, got, want)
		}
	}
	a.log.SetCurrentItem(2)
	if a.change().ID != "" {
		t.Fatal("Load More row must not resolve to a revision")
	}
	a.toggleChangeMark()
	if len(a.markedChanges) != 0 {
		t.Fatal("Load More row must not be markable")
	}
	a.snapshot.Changes = a.snapshot.Changes[:1]
	a.renderChanges()
	if a.log.GetItemCount() != 1 {
		t.Fatal("short history must not offer Load More")
	}
	a.snapshot.Changes = append(a.snapshot.Changes, jj.Change{ID: "two", Change: "second"})
	a.filters[changes] = "no matches"
	a.renderChanges()
	if a.log.GetItemCount() != 2 {
		t.Fatal("local search must retain Load More even with no loaded matches")
	}
}

func TestHistoryEntryPoints(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "jj.toml"))
	if err := os.WriteFile(filepath.Join(dir, "jj.toml"), []byte("[user]\nname='Test'\nemail='test@example.invalid'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("jj", "git", "init", filepath.Join(dir, "repo")).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	runner, err := jj.Open(filepath.Join(dir, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if result := runner.JJ(false, false, "new", "-m", "history"); result.Err != nil {
			t.Fatal(result.Stderr)
		}
	}
	if result := runner.JJ(false, false, "bookmark", "create", "topic"); result.Err != nil {
		t.Fatal(result.Stderr)
	}
	runner.HistoryLimit = 2
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"Bookmark Enter", "Tug picker", "Rebase picker"} {
		t.Run(mode, func(t *testing.T) {
			a := &app{runner: runner, snapshot: snapshot, historyBatch: 2, screen: tview.NewApplication().SetScreen(tcell.NewSimulationScreen("")), pages: tview.NewPages(), footer: textView(), previewView: textView(), statusView: textView(), body: tview.NewFlex(), left: tview.NewFlex(), right: tview.NewFlex(), refs: listView(false), log: revisionListView(), journal: listView(false), focus: bookmarks, source: files, tab: 0}
			a.workingFiles = a.newFileBrowser(files, "No files")
			a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
			a.refsShown = []jj.Ref{{Name: "topic", Target: snapshot.Working().ID}}
			a.refs.AddItem("topic", "", 0, nil)
			a.renderChanges()
			a.bindings = a.defaultBindings()
			a.pages.AddPage("main", a.body, true, true)
			a.screen.SetRoot(a.pages, true)
			finished := make(chan error, 1)
			go func() { finished <- a.screen.Run() }()
			defer func() {
				a.screen.Stop()
				if err := <-finished; err != nil {
					t.Error(err)
				}
			}()
			wait := func() {
				t.Helper()
				deadline := time.Now().Add(5 * time.Second)
				for {
					done := false
					a.screen.QueueUpdateDraw(func() { done = !a.working && !a.loadingPreview })
					if done {
						return
					}
					if time.Now().After(deadline) {
						t.Fatal("history load timed out")
					}
					time.Sleep(time.Millisecond)
				}
			}
			a.screen.QueueUpdateDraw(func() {
				if mode == "Bookmark Enter" {
					a.keys(tcell.NewEventKey(tcell.KeyEnter, 0, 0))
				} else if mode == "Tug picker" {
					a.tug()
					a.modal.view.SetCurrentItem(1)
					a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
				} else {
					a.chooseTarget("Rebase target", "", func(jj.Change) { t.Error("loading selected a revision") })
				}
			})
			wait()
			for _, enter := range []bool{true, false} {
				a.screen.QueueUpdateDraw(func() {
					view := a.view(bookmarks).(*styledList)
					if a.modal != nil {
						view = a.modal.view
					}
					if label, _ := view.GetItemText(view.GetItemCount() - 1); label != loadMoreHistoryLabel {
						t.Errorf("%s missing more row", mode)
						return
					}
					if enter {
						view.SetCurrentItem(view.GetItemCount() - 1)
						event := tcell.NewEventKey(tcell.KeyEnter, 0, 0)
						if forwarded := a.keys(event); forwarded != nil {
							view.InputHandler()(forwarded, nil)
						}
					} else {
						a.keys(tcell.NewEventKey(tcell.KeyRune, 'L', 0))
					}
				})
				wait()
			}
			a.screen.QueueUpdateDraw(func() {
				entries := a.snapshot.Changes
				if mode == "Bookmark Enter" {
					entries = a.refHistory.entries
				} else if a.modal == nil {
					t.Error("loading closed revision picker")
				}
				if len(entries) != 6 {
					t.Errorf("loaded %d revisions, want 6", len(entries))
				}
			})
		})
	}
}
