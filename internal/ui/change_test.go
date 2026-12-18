package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"lj/internal/config"
	"lj/internal/jj"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestChangesShowAndSearchTags(t *testing.T) {
	a := &app{log: revisionListView(), snapshot: jj.Snapshot{
		Changes:   []jj.Change{{ID: "abcd", Description: "Example commit"}, {ID: "efab", Description: "Other commit"}},
		Tags:      []jj.Ref{{Name: "v1.2", Target: "abcd"}, {Name: "v1.2", Target: "abcd", Remote: "origin"}},
		Bookmarks: []jj.Ref{{Name: "topic", Remote: "origin", Target: "abcd"}},
	}}
	a.filters[changes] = "v1.2"
	a.renderChanges()
	label, _ := a.log.GetItemText(0)
	if len(a.changesShown) != 1 || !strings.Contains(label, "[fuchsia::b]topic@origin v1.2[-::-] Example commit") || strings.Count(label, "v1.2") != 1 {
		t.Fatalf("filter did not find a single tagged change: %q, %+v", label, a.changesShown)
	}
}

func TestCherryPick(t *testing.T) {
	runner, cmd := historyTestRepo(t)
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(runner.Root, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lookup := func(rev string) jj.Change {
		t.Helper()
		c, err := jj.Lookup(runner.Changes(rev))
		if err != nil {
			t.Fatalf("%s: %v", rev, err)
		}
		return c
	}
	cmd("describe", "-m", "base")
	cmd("bookmark", "create", "base")
	for _, name := range []string{"first", "second"} {
		cmd("new", "-m", name)
		write(name)
	}
	cmd("bookmark", "create", "feature")
	cmd("new", "base")
	write("draft")
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	first, second := lookup("feature-"), lookup("feature")
	wc := snapshot.Working()
	a, _, run := historyTestApp(t, runner, snapshot)
	pick := func(title string, i int) {
		t.Helper()
		run(func() {
			if a.modal == nil || a.modal.title != title || i < 0 || i >= len(a.modal.shown) {
				t.Errorf("missing %s option %d: %s", title, i, a.message)
				return
			}
			if title == "Cherry-pick changes?" && a.modal.view.GetCurrentItem() != 0 {
				t.Error("confirmation must default to Cancel")
			}
			a.modal.view.SetCurrentItem(i)
			a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
		})
	}
	run(func() {
		a.renderChanges()
		a.log.SetCurrentItem(slices.IndexFunc(a.changesShown, func(c jj.Change) bool { return c.ID == second.ID }))
		a.keys(tcell.NewEventKey(tcell.KeyRune, 'C', 0))
	})
	pick("Cherry-pick", 1)
	target := -1
	run(func() {
		if a.modal != nil {
			target = slices.IndexFunc(a.modal.shown, func(row item) bool { return strings.Contains(row.search, wc.Parents[0]) })
		}
	})
	pick("Cherry-pick onto", target)
	pick("Cherry-pick changes?", 1)
	copy := lookup("base+ ~ (@ | feature-)")
	if copy.Change == second.Change || copy.Description != "second" || lookup("@").ID != wc.ID || lookup("base").ID != wc.Parents[0] {
		t.Fatal("onto must copy only the selected change without moving @ or base")
	}
	run(func() {
		a.closeMenu()
		a.showBookmarkHistory(jj.Ref{Name: "feature", Target: second.ID}, []jj.Change{second, first})
		a.keys(tcell.NewEventKey(tcell.KeyRune, ' ', 0))
		a.refHistory.list.SetCurrentItem(1)
		a.keys(tcell.NewEventKey(tcell.KeyRune, ' ', 0))
		a.keys(tcell.NewEventKey(tcell.KeyRune, 'C', 0))
	})
	pick("Cherry-pick", 0)
	pick("Cherry-pick changes?", 1)
	if lookup("@").Change != wc.Change || lookup("@-").Description != "second" || lookup("@--").Description != "first" || lookup("@---").ID != wc.Parents[0] {
		t.Fatal("marked stack not inserted in order before @")
	}
	if lookup("feature").ID != second.ID || lookup("feature-").ID != first.ID || lookup("@--").Change == first.Change {
		t.Fatal("expected independent copies with unchanged originals")
	}
	for _, name := range []string{"first", "second", "draft"} {
		if data, err := os.ReadFile(filepath.Join(runner.Root, name)); err != nil || string(data) != name {
			t.Fatalf("missing %s after insert: %v", name, err)
		}
	}
}

func TestWorkingCopyActionsUseFocusedRevision(t *testing.T) {
	for _, p := range []pane{changes, bookmarks} {
		t.Run(paneNames[p], func(t *testing.T) {
			runner, cmd := historyTestRepo(t)
			cmd("commit", "-m", "target")
			cmd("describe", "-m", "other")
			snapshot, _, err := runner.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			target, err := jj.Lookup(runner.Changes("@-"))
			if err != nil {
				t.Fatal(err)
			}
			a, _, run := historyTestApp(t, runner, snapshot)
			selectTarget := func() {
				run(func() {
					a.renderChanges()
					if p == bookmarks {
						a.log.SetCurrentItem(0)
						a.showBookmarkHistory(jj.Ref{Name: "feature", Target: target.ID}, []jj.Change{target})
					} else {
						a.setFocus(changes)
					}
					list, rows := a.revisionList(p)
					list.SetCurrentItem(slices.IndexFunc(rows, func(c jj.Change) bool { return c.ID == target.ID }))
				})
			}
			press := func(key rune) { run(func() { a.keys(tcell.NewEventKey(tcell.KeyRune, key, 0)) }) }
			selectTarget()
			press('n')
			if wc := a.snapshot.Working(); wc.ID == snapshot.Working().ID || !slices.Equal(wc.Parents, []string{target.ID}) {
				t.Fatal("new did not create a child of the focused revision")
			}
			selectTarget()
			run(func() {
				list, rows := a.revisionList(p)
				row := &rows[list.GetCurrentItem()]
				row.Immutable = true
				a.keys(tcell.NewEventKey(tcell.KeyRune, 'e', 0))
				row.Immutable = false
				if a.modal != nil || a.message != "Select a mutable change to edit" {
					t.Error("edit did not reject the immutable revision")
				}
			})
			press('e')
			run(func() {
				if a.modal == nil || a.modal.title != "Edit selected change?" || a.modal.view.GetCurrentItem() != 0 {
					t.Error("edit must ask for confirmation with Cancel selected")
					return
				}
				a.modal.view.SetCurrentItem(1)
				a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
			})
			if a.snapshot.Working().ID != target.ID {
				t.Fatal("edit did not make the focused revision the working copy")
			}
		})
	}
}

func TestReorder(t *testing.T) {
	runner, cmd := historyTestRepo(t)
	repo := runner.Root
	remote := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("bare init: %v %s", err, out)
	}
	for _, name := range []string{"one", "two"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		cmd("commit", "-m", name)
	}
	cmd("git", "remote", "add", "origin", remote)
	cmd("bookmark", "create", "feature", "-r", "@-")
	cmd("git", "push", "--bookmark", "feature", "--remote", "origin")
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	a, _, run := historyTestApp(t, runner, snapshot)
	run(func() {
		a.renderChanges()
		a.log.SetCurrentItem(1)
	})
	for step, key := range []tcell.Key{tcell.KeyCtrlJ, tcell.KeyCtrlK} {
		run(func() { a.keys(tcell.NewEventKey(key, 0, 0)) })
		run(func() {
			if a.modal == nil || a.modal.view.GetCurrentItem() != 0 || step == 0 && !strings.Contains(a.modal.rows[1].title, "published") {
				t.Errorf("missing safe confirmation: %s", a.message)
				return
			}
			a.modal.view.SetCurrentItem(1)
			a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
		})
		run(func() {
			if a.log.GetCurrentItem() != 2-step || a.change().Change != snapshot.Changes[1].Change || a.snapshot.Working().Change != snapshot.Working().Change {
				t.Errorf("step %d: selection or working copy changed: %s", step, a.message)
			}
		})
		order := []string{"one", "two"}
		if step == 1 {
			slices.Reverse(order)
		}
		for i, name := range order {
			rev := []string{"@-", "@--"}[i]
			c, err := jj.Lookup(runner.Changes(rev))
			if err != nil || c.Description != name || c.Conflict {
				t.Fatalf("%s: expected %s, got %s (%v)", rev, name, c.Description, err)
			}
		}
		if ref, err := jj.Lookup(runner.Changes("feature@origin")); err != nil || ref.ID != snapshot.Changes[1].ID {
			t.Fatal("remote bookmark moved during reorder")
		}
		if ref, err := jj.Lookup(runner.Changes("feature")); err != nil || ref.Change != snapshot.Changes[1].Change {
			t.Fatal("local bookmark did not follow its change")
		}
	}
	run(func() { a.keys(tcell.NewEventKey(tcell.KeyCtrlJ, 0, 0)) })
	cmd("new", "--no-edit", "@--", "-m", "sibling")
	run(func() {
		if a.modal == nil {
			t.Error("expected reorder confirmation")
			return
		}
		a.modal.view.SetCurrentItem(1)
		a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	})
	if c, err := jj.Lookup(runner.Changes("@-")); err != nil || c.Description != "two" {
		t.Fatal("reordered after the parent became a branch point")
	}
}

func TestChangeSearch(t *testing.T) {
	c := jj.Change{ID: "abcd1234", Change: "qpstuv", Description: "Fix parser"}
	for _, q := range []string{"ABCD1", "qpst", "PARSER", ""} {
		if !matchesChange(c, q) {
			t.Error(q)
		}
	}
	for _, q := range []string{"1234", "pst", "absent"} {
		if matchesChange(c, q) {
			t.Error(q)
		}
	}
	c.ChangePrefix, c.IDPrefix = "qp", "abc"
	if got := changeLabel(c); got != "  [fuchsia::b]qp[-::-]stuv [blue::b]abc[-::-]d1234  Fix parser" {
		t.Fatal(got)
	}
}

func TestMarkChanges(t *testing.T) {
	a := &app{focus: changes, source: changes, busy: true, previewView: textView(), footer: textView(), log: revisionListView()}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.views[changes] = a.log
	a.bindings = a.defaultBindings()
	a.snapshot.Changes = []jj.Change{
		{ID: "aaa", Change: "zzzz", Parents: []string{"bbb"}},
		{ID: "bbb", Change: "yyyy", Parents: []string{"ccc"}},
		{ID: "ccc", Change: "xxxx", Parents: []string{"ddd"}},
	}
	a.renderChanges()
	press := func(key tcell.Key, ch rune, mods tcell.ModMask) {
		t.Helper()
		if a.keys(tcell.NewEventKey(key, ch, mods)) != nil {
			t.Fatal("unhandled selection key")
		}
	}
	press(tcell.KeyRune, ' ', 0)
	press(tcell.KeyDown, 0, tcell.ModShift)
	press(tcell.KeyDown, 0, tcell.ModShift)
	press(tcell.KeyUp, 0, tcell.ModShift)
	if a.log.GetCurrentItem() != 1 || a.markedChanges["ccc"] || len(a.markedChanges) != 2 {
		t.Fatal("reversing did not shrink the range")
	}
	press(tcell.KeyUp, 0, tcell.ModShift)
	if a.log.GetCurrentItem() != 0 || !a.markedChanges["aaa"] || len(a.markedChanges) != 1 {
		t.Fatal("returning to the anchor did not preserve the manual mark")
	}
	press(tcell.KeyRune, 'J', 0)
	press(tcell.KeyRune, 'J', 0)
	press(tcell.KeyRune, 'K', 0)
	if a.log.GetCurrentItem() != 1 || len(a.markedChanges) != 2 {
		t.Fatal("K did not shrink the range selected with J")
	}
	press(tcell.KeyRune, 'J', 0)
	if stackParent(a.stackSources(changes)) != "ddd" {
		t.Fatal("range did not mark the stack")
	}
	a.log.SetCurrentItem(1)
	if label, _ := a.log.GetItemText(1); label != highlightChange("  "+changeLabel(a.changesShown[1])) {
		t.Fatalf("missing row highlight: %q", label)
	}
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	a.log.SetRect(0, 0, 60, 6)
	a.log.Draw(screen)
	marker, _, _, _ := screen.GetContent(1, 2)
	ch, _, style, _ := screen.GetContent(5, 2)
	_, bg, attrs := style.Decompose()
	if marker != '*' || ch != 'y' || bg != tcell.PaletteColor(238) || attrs&tcell.AttrReverse != 0 {
		t.Fatalf("marked row rendered marker %q and text %q with attributes %v", marker, ch, attrs)
	}
	command := config.Command{Argv: []string{"show", "{change_ids}", "--stat"}}
	if args, ok := a.customArgs(command); !ok || !slices.Equal(args, []string{"show", "zzzz", "yyyy", "xxxx", "--stat"}) {
		t.Fatal(args, ok)
	}
	press(tcell.KeyRune, ' ', 0)
	if stackParent(a.stackSources(changes)) != "" {
		t.Fatal("accepted a stack with a gap")
	}
	a.busy = false
	press(tcell.KeyRune, 'C', 0)
	a.busy = true
	if a.modal != nil || !strings.Contains(a.message, "contiguous") || len(a.markedChanges) != 2 {
		t.Fatal("cherry-pick must reject gaps without clearing marks")
	}
	press(tcell.KeyEsc, 0, 0)
	if len(a.markedChanges) != 0 || stackParent(a.stackSources(changes)) != "ccc" {
		t.Fatal("Esc did not restore single-change squash")
	}
	if _, ok := a.customArgs(command); ok {
		t.Fatal("plural placeholder accepted without marks")
	}
}

func TestChangesCollapseRendering(t *testing.T) {
	a := &app{
		screen: tview.NewApplication(), footer: textView(), previewView: textView(), statusView: textView(),
		body: tview.NewFlex(), left: tview.NewFlex(), right: tview.NewFlex(),
		refs: listView(false), log: revisionListView(), journal: listView(false), focus: changes, height: 40, busy: true,
	}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
	a.left.SetDirection(tview.FlexRow)
	a.right.SetDirection(tview.FlexRow)
	a.snapshot.Changes = []jj.Change{
		{ID: "head", Change: "head", Working: true, GraphHeader: "@ head", GraphDetail: "│ description"},
		{ID: "base", Change: "base", GraphHeader: "○ base", GraphDetail: "│ older description"},
	}
	a.bindings = a.defaultBindings()
	a.renderChanges()
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(160, 40)
	a.body.SetRect(0, 0, 160, 40)
	draw := func() string {
		screen.Clear()
		a.layout()
		a.titles()
		a.body.Draw(screen)
		var text strings.Builder
		for y := 0; y < 40; y++ {
			for x := 0; x < 160; x++ {
				r, _, _, _ := screen.GetContent(x, y)
				text.WriteRune(r)
			}
			text.WriteByte('\n')
		}
		return text.String()
	}
	if text := draw(); !strings.Contains(text, "description") {
		t.Fatal("expanded details missing")
	}
	press := func(key rune) {
		if a.keys(tcell.NewEventKey(tcell.KeyRune, key, 0)) != nil {
			t.Fatalf("unhandled %c", key)
		}
	}
	press('D')
	if text := draw(); strings.Contains(text, "description") || !strings.Contains(text, "head") || !strings.Contains(text, "Compact (D)") {
		t.Fatal("compact details rendering incorrect")
	}
	press('D')
	if text := draw(); !strings.Contains(text, "description") {
		t.Fatal("details did not expand")
	}
	press('-')
	if text := draw(); !strings.Contains(text, "Minimized (-)") {
		t.Fatalf("minimized hint missing: minimized=%v title=%q\n%s", a.minimized[changes], a.log.GetTitle(), text)
	}
	_, _, _, height := a.log.GetRect()
	if height != 2 || a.left.GetItemCount() != 4 || a.right.GetItemCount() != 2 {
		t.Fatalf("minimized layout: %d", height)
	}
	press('-')
	draw()
	_, _, _, height = a.log.GetRect()
	if height <= 2 {
		t.Fatal("pane did not restore")
	}
	a.markedChanges = map[string]bool{"base": true}
	a.foldedAt, a.foldedCount, a.foldedChanges = "head", 1, a.snapshot.Changes[:1]
	a.renderChanges()
	if text := draw(); !strings.Contains(text, "+ ") || strings.Contains(text, "[+]") || !strings.Contains(text, "~ 1 folded · → expand") {
		t.Fatal("fold summary missing")
	}
	a.busy = false
	if a.keys(tcell.NewEventKey(tcell.KeyRight, 0, 0)) != nil {
		t.Fatal("Right not handled")
	}
	if a.foldedAt != "" || len(a.changesShown) != 2 {
		t.Fatal("fold did not expand")
	}
	if !a.markedChanges["base"] {
		t.Fatal("folding lost the hidden revision mark")
	}
}

func TestCopySelectionLeavesOtherListsUnchanged(t *testing.T) {
	a := &app{focus: changes, journal: listView(false)}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	for _, p := range []pane{files, bookmarks, changes} {
		a.focus = p
		if a.handleCopyListKey("Shift+↓") {
			t.Fatalf("copy selection intercepted marking in %s", paneNames[p])
		}
	}
	a.focus = history
	a.evolutionLog.active = true
	if a.handleCopyListKey("Shift+↓") {
		t.Fatal("Command Log selection intercepted Evolution")
	}
	a.modal = &menu{view: listView(false)}
	if a.handleCopyListKey("Shift+↓") {
		t.Fatal("ordinary menus must not support copy ranges")
	}
}
