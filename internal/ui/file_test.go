package ui

import (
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

func TestFileTreeSelection(t *testing.T) {
	rows := []jj.File{{Path: "dir/one", Status: "A"}, {Path: "dir/nested/two", Status: "M"}, {Path: "other", Status: "D"}}
	collapsed := map[string]bool{"dir": true}
	tree := fileTree(rows, "", collapsed)
	if len(tree) != 2 || !tree[0].directory() || len(tree[0].members) != 2 {
		t.Fatalf("collapsed tree: %+v", tree)
	}
	filtered := fileTree(rows, "two", collapsed)
	if len(filtered) != 3 || filtered[2].file.Path != "dir/nested/two" || len(filtered[0].members) != 2 {
		t.Fatalf("filtered tree: %+v", filtered)
	}
	if n := markedCount(tree[0].members, map[string]bool{"dir/one": true, "other": true}); n != 1 {
		t.Fatalf("marked %d descendants, want 1", n)
	}
}

func TestFilesFilterShortcutUsesSharedInput(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: files, busy: true}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.workingFiles.entries = []jj.File{{Path: "dir/example.go"}}
	a.workingFiles.render()
	a.workingFiles.list.SetCurrentItem(1)
	a.bindings = a.defaultBindings()
	if a.keys(tcell.NewEventKey(tcell.KeyCtrlS, 0, 0)) != nil {
		t.Fatal("Files did not handle Ctrl+S")
	}
	if a.modal == nil || a.modal.title != "Filter commits" || len(a.modal.shown) < 2 || a.modal.shown[1].title != "Enter author to filter by" {
		t.Fatal("Files did not open the shared Path/Author menu")
	}
	a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	if input, ok := a.input.(*tview.InputField); !ok || input.GetText() != "" {
		t.Fatal("Files should open the same empty path input")
	}
}

func pressHunkOption(t *testing.T, a *app, run func(func()), index int) {
	t.Helper()
	run(func() {
		if a.modal == nil || len(a.modal.shown) != 2 || a.modal.view.GetCurrentItem() != 0 || a.modal.shown[0].title != "In lj" || a.modal.shown[1].title != "Native JJ editor" {
			t.Error("expected both hunk pickers with lj selected")
			return
		}
		a.modal.view.SetCurrentItem(index)
		a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	})
}

func TestNativeHunkOption(t *testing.T) {
	runner, cmd := historyTestRepo(t)
	configText := `[ui]
diff-editor = "pick"
[merge-tools.pick]
program = "sh"
edit-args = ["-c", 'test ! -e "$1/other" && printf "%s" "$LJ_PICK" > "$1/part"', "pick", "$right"]
`
	if err := os.WriteFile(os.Getenv("JJ_CONFIG"), []byte(configText), 0600); err != nil {
		t.Fatal(err)
	}
	middle := strings.Repeat("same\n", 12)
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(runner.Root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("part", "first\n"+middle+"last\n")
	cmd("commit", "-m", "base")
	write("part", "FIRST\n"+middle+"LAST\n")
	write("other", "unmarked\n")
	want := "FIRST\n" + middle + "last\n"
	t.Setenv("LJ_PICK", want)
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	a, _, run := historyTestApp(t, runner, snapshot)
	run(func() {
		a.workingFiles.entries = snapshot.Files
		a.workingFiles.marked["part"] = true
		a.workingFiles.render()
		a.setFocus(files)
	})
	run(func() { a.keys(tcell.NewEventKey(tcell.KeyRune, 'h', 0)) })
	pressHunkOption(t, a, run, 1)
	run(func() {
		field, ok := a.input.(*tview.TextArea)
		if !ok || a.picking != nil {
			t.Error("native picker should prompt for description first")
			return
		}
		field.SetText("first only", false)
		field.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	})
	if got := runner.JJ(true, false, jj.ShowFile("@-", "part")...); got.Err != nil || got.Stdout != want {
		t.Fatalf("wrong native hunk selection: %q %s", got.Stdout, got.Stderr)
	}
	if rows, err := jj.DecodeFiles(runner.Files("@")); err != nil || len(rows) != 2 {
		t.Fatalf("expected remaining hunk and unmarked file: %v %v", rows, err)
	}
}

func TestCommitHunks(t *testing.T) {
	runner, cmd := historyTestRepo(t)
	const name = "part [1]"
	middle := strings.Repeat("unchanged\n", 12)
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(runner.Root, path), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(name, "first\n"+middle+"last\n")
	cmd("commit", "-m", "base")
	cmd("bookmark", "create", "feature", "-r", "@-")
	write(name, "FIRST\n"+middle+"LAST\n")
	write("other", "unmarked\n")
	want := "FIRST\n" + middle + "last\n"
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	a, _, run := historyTestApp(t, runner, snapshot)
	run(func() {
		a.follow.FollowNearest = true
		a.workingFiles.entries = snapshot.Files
		a.workingFiles.render()
		a.setFocus(files)
		a.workingFiles.list.SetCurrentItem(2)
	})
	press := func(key tcell.Key, ch rune) {
		t.Helper()
		run(func() { a.keys(tcell.NewEventKey(key, ch, 0)) })
	}
	press(tcell.KeyRune, 'h')
	pressHunkOption(t, a, run, 0)
	if a.picking == nil || len(a.previewHunks) != 2 || a.input != nil || a.focus != preview {
		t.Fatalf("expected two hunks before description: %v %s", a.previewHunks, a.message)
	}
	press(tcell.KeyRune, 'c')
	if a.input != nil || !strings.Contains(a.message, "Mark hunks") {
		t.Fatal("empty selection allowed a commit")
	}
	press(tcell.KeyRune, ' ')
	press(tcell.KeyRune, 'j')
	press(tcell.KeyRune, ' ')
	press(tcell.KeyRune, ' ')
	press(tcell.KeyRune, 'c')
	run(func() {
		field, ok := a.input.(*tview.TextArea)
		if !ok {
			t.Error("c did not prompt for a description")
			return
		}
		field.SetText("first only", false)
		field.InputHandler()(tcell.NewEventKey(tcell.KeyEsc, 0, 0), nil)
	})
	press(tcell.KeyEsc, 0)
	run(func() {
		if a.picking != nil || a.focus != files {
			t.Error("Esc did not return to Files")
		}
		a.workingFiles.marked[name] = true
		a.reviewPatch()
	})
	press(tcell.KeyRune, 'h')
	pressHunkOption(t, a, run, 0)
	run(func() {
		h := a.picking.hunks[a.previewHunks[0]]
		if h.selected == 0 || h.selected != h.total {
			t.Error("first hunk was not restored after Esc")
		}
	})
	press(tcell.KeyRune, 'c')
	run(func() {
		field, ok := a.input.(*tview.TextArea)
		if !ok || field.GetText() != "first only" {
			t.Error("working-copy preview did not restore the commit draft")
			return
		}
		field.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	})
	parent, err := jj.Lookup(runner.Changes("@-"))
	if err != nil || parent.Description != "first only" {
		t.Fatalf("expected partial commit: %v %s", err, parent.Description)
	}
	if got := runner.JJ(true, false, jj.ShowFile("@-", name)...); got.Err != nil || got.Stdout != want {
		t.Fatalf("wrong committed hunks: %q %s", got.Stdout, got.Stderr)
	}
	if got := runner.JJ(true, false, jj.ShowFile("@", name)...); got.Stdout != "FIRST\n"+middle+"LAST\n" {
		t.Fatal("unselected hunk was lost")
	}
	if rows, err := jj.DecodeFiles(runner.Files("@")); err != nil || len(rows) != 2 {
		t.Fatalf("expected remaining hunk and unmarked file: %v %v", rows, err)
	}
	if ref, err := jj.Lookup(runner.Changes("feature")); err != nil || ref.ID != parent.ID {
		t.Fatal("bookmark did not follow partial commit")
	}
}

func TestCommitSelectedLines(t *testing.T) {
	runner, cmd := historyTestRepo(t)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(runner.Root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	middle := strings.Repeat("same\n", 12)
	write("a", "keep\nremove\n"+middle+"end\n")
	write("deleted", "gone\nstay\n")
	write("replacement", "old")
	cmd("commit", "-m", "base")
	write("a", "first\nsecond\nthird\n"+middle+"end\nlast\nextra\n")
	write("added", "skip\npick")
	write("replacement", "new")
	if err := os.Remove(filepath.Join(runner.Root, "deleted")); err != nil {
		t.Fatal(err)
	}
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	a, screen, run := historyTestApp(t, runner, snapshot)
	run(func() {
		screen.SetSize(132, 56)
		a.workingFiles.entries = snapshot.Files
		a.workingFiles.render()
		a.setFocus(files)
	})
	run(func() { a.keys(tcell.NewEventKey(tcell.KeyRune, 'h', 0)) })
	pressHunkOption(t, a, run, 0)
	run(func() {
		if a.picking == nil || len(a.previewHunks) != 5 {
			t.Errorf("unexpected hunks: %v %s", a.previewHunks, a.message)
			return
		}
		press := func(ch rune) { a.keys(tcell.NewEventKey(tcell.KeyRune, ch, 0)) }
		down := func() { a.keys(tcell.NewEventKey(tcell.KeyDown, 0, 0)) }
		down()
		down()
		press(' ')
		down()
		press('v')
		down()
		press(' ')
		if len(a.picking.marked) != 3 || a.textSelection[preview].active {
			t.Error("range did not mark both additions and keep the deletion")
		}
		a.drawTextSelection(screen)
		x, y, _, _ := a.previewView.GetInnerRect()
		offset, _ := a.previewView.GetScrollOffset()
		if ch, _, _, _ := screen.GetContent(x, y+a.previewHunks[0]-offset); ch != '◐' {
			t.Errorf("missing partial marker: %q", ch)
		}
		down()
		down()
		press(' ')
		if len(a.picking.marked) != 3 {
			t.Error("context line changed selection")
		}
		press('j')
		a.moveTextCursor(a.previewView, slices.Index(a.picking.lines, "+last"))
		press(' ')
		press('n')
		down()
		down()
		press(' ')
		press('n')
		down()
		press(' ')
		press('n')
		a.moveTextCursor(a.previewView, slices.Index(a.picking.lines, "+new"))
		press(' ')
		press('c')
		field, ok := a.input.(*tview.TextArea)
		if !ok {
			t.Errorf("missing commit input: %s", a.message)
			return
		}
		field.SetText("selected lines", false)
		field.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	})
	for name, want := range map[string]string{"a": "keep\nfirst\nsecond\n" + middle + "end\nlast\n", "added": "pick", "deleted": "stay\n", "replacement": "old\nnew"} {
		if got := runner.JJ(true, false, jj.ShowFile("@-", name)...); got.Err != nil || got.Stdout != want {
			t.Errorf("%s committed %q, want %q: %s", name, got.Stdout, want, got.Stderr)
		}
	}
	if got := runner.JJ(true, false, jj.ShowFile("@", "a")...); got.Stdout != "first\nsecond\nthird\n"+middle+"end\nlast\nextra\n" {
		t.Fatal("working copy lost unselected lines")
	}
}

func TestCommitLinesAcrossPickerExits(t *testing.T) {
	runner, _ := historyTestRepo(t)
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(runner.Root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a", "first\nsecond\n")
	write("b", "third\nfourth\n")
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	a, _, run := historyTestApp(t, runner, snapshot)
	run(func() {
		a.workingFiles.entries = snapshot.Files
		a.workingFiles.render()
		a.setFocus(files)
	})
	press := func(key tcell.Key, r rune) {
		run(func() { a.keys(tcell.NewEventKey(key, r, 0)) })
	}
	open := func(row int) {
		run(func() { a.workingFiles.list.SetCurrentItem(row) })
		press(tcell.KeyRune, 'h')
		pressHunkOption(t, a, run, 0)
		if a.picking == nil || len(a.previewHunks) != 1 {
			t.Fatalf("expected a single file patch: %s", a.message)
		}
	}
	open(1)
	press(tcell.KeyRune, ' ')
	press(tcell.KeyEsc, 0)
	run(func() { a.workingFiles.marked["b"] = true })
	press(tcell.KeyEsc, 0)
	run(func() {
		if len(a.workingFiles.partial) != 0 || !a.workingFiles.marked["b"] {
			t.Error("Esc in Files must clear only line marks")
		}
		clear(a.workingFiles.marked)
	})
	open(1)
	press(tcell.KeyDown, 0)
	press(tcell.KeyRune, ' ')
	press(tcell.KeyEsc, 0)
	run(func() { a.refresh("", "") })
	open(2)
	press(tcell.KeyDown, 0)
	press(tcell.KeyDown, 0)
	press(tcell.KeyRune, ' ')
	press(tcell.KeyRune, 'c')
	run(func() {
		field, ok := a.input.(*tview.TextArea)
		if !ok || a.workingFiles.markedLines() != 2 {
			t.Error("expected both line marks in commit prompt")
			return
		}
		field.SetText("two lines", false)
		field.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	})
	if len(a.workingFiles.partial) != 0 {
		t.Fatal("commit did not clear marks")
	}
	for name, want := range map[string]string{"a": "first\n", "b": "fourth\n"} {
		if got := runner.JJ(true, false, jj.ShowFile("@-", name)...); got.Err != nil || got.Stdout != want {
			t.Fatalf("%s committed %q, want %q: %s", name, got.Stdout, want, got.Stderr)
		}
	}
	open(1)
	press(tcell.KeyRune, ' ')
	press(tcell.KeyEsc, 0)
	write("a", "changed\n")
	run(func() { a.refresh("", "") })
	if len(a.workingFiles.partial) != 0 {
		t.Fatal("line marks survived a working-copy change")
	}
}

func TestCommitHunksAcrossFiles(t *testing.T) {
	runner, cmd := historyTestRepo(t)
	middle := strings.Repeat("same\n", 12)
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(runner.Root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a", "old\n"+middle+"end")
	cmd("commit", "-m", "base")
	write("a", "extra\nold\n"+middle+"changed")
	write("b", "new file\n")
	write("c", "not selected\n")
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	a, screen, run := historyTestApp(t, runner, snapshot)
	run(func() {
		screen.SetSize(130, 42)
		a.workingFiles.entries = snapshot.Files
		a.workingFiles.render()
		a.setFocus(files)
	})
	run(func() { a.keys(tcell.NewEventKey(tcell.KeyRune, 'h', 0)) })
	pressHunkOption(t, a, run, 0)
	run(func() {
		if a.picking == nil || len(a.previewHunks) != 4 {
			t.Errorf("expected four hunks: %s", a.message)
			return
		}
		for _, key := range "j " {
			a.keys(tcell.NewEventKey(tcell.KeyRune, key, 0))
		}
		a.drawTextSelection(screen)
		x, y, _, _ := a.previewView.GetInnerRect()
		offset, _ := a.previewView.GetScrollOffset()
		if ch, _, _, _ := screen.GetContent(x, y+a.previewHunks[1]-offset); ch != '✓' {
			t.Errorf("marked header not visible: %q", ch)
		}
		for _, key := range "n c" {
			a.keys(tcell.NewEventKey(tcell.KeyRune, key, 0))
		}
		field, ok := a.input.(*tview.TextArea)
		if !ok {
			t.Error("missing commit prompt")
			return
		}
		field.SetText("two files", false)
		field.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	})
	for name, want := range map[string]string{"a": "old\n" + middle + "changed", "b": "new file\n"} {
		if got := runner.JJ(true, false, jj.ShowFile("@-", name)...); got.Err != nil || got.Stdout != want {
			t.Fatalf("%s committed %q, want %q: %s", name, got.Stdout, want, got.Stderr)
		}
	}
	if rows, err := jj.DecodeFiles(runner.Files("@")); err != nil || len(rows) != 2 || rows[0].Path != "a" || rows[1].Path != "c" {
		t.Fatalf("unexpected remaining changes: %+v (%v)", rows, err)
	}
}

func TestConflictFileRendering(t *testing.T) {
	a := &app{busy: true}
	b := a.newFileBrowser(files, "No working-copy changes")
	b.entries = []jj.File{{Path: "conflict.txt", Status: "!"}}
	b.render()
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(60, 10)
	b.list.SetBorder(false)
	b.list.SetRect(0, 0, 60, 10)
	b.list.Draw(screen)
	found := false
	for y := 0; y < 10; y++ {
		for x := 0; x < 60; x++ {
			r, _, style, _ := screen.GetContent(x, y)
			if r == '!' {
				fg, _, _ := style.Decompose()
				if fg != tcell.ColorRed {
					t.Fatal("conflicted file marker is not red")
				}
				found = true
			}
		}
	}
	if !found || !strings.Contains(workingSummary(jj.Snapshot{Files: b.entries}), "1 conflicted files") {
		t.Fatal("inherited conflict is not visible in files/status")
	}
}

func TestAbsorbMarkedFiles(t *testing.T) {
	a := &app{focus: files, footer: textView(), pages: tview.NewPages(), screen: tview.NewApplication()}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.snapshot.Files = []jj.File{{Path: "selected", Status: "M"}, {Path: "other", Status: "M"}}
	a.snapshot.Changes = []jj.Change{{ID: "abc12345", IDPrefix: "ab", Change: "qpstuvwx", ChangePrefix: "qp", Working: true}}
	a.bindings = a.defaultBindings()
	press := func() { a.keys(tcell.NewEventKey(tcell.KeyRune, 'A', 0)) }
	press()
	if a.modal != nil || a.message != "Mark files with Space first" {
		t.Fatal("absorb must require marks")
	}
	a.workingFiles.marked["selected"] = true
	press()
	if a.modal == nil || a.modal.view.GetCurrentItem() != 0 || a.modal.rows[0].title != "Cancel" || !strings.Contains(a.modal.rows[3].title, "1 marked") {
		t.Fatal("absorb must confirm only the marked scope and default to Cancel")
	}
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	checkPrefixes := func(row int) {
		t.Helper()
		screen.SetSize(110, 24)
		a.pages.SetRect(0, 0, 110, 24)
		a.pages.Draw(screen)
		x, y, width, _ := a.modal.view.GetInnerRect()
		for _, prefix := range []rune{'q', 'a'} {
			found := false
			for col := x; col < x+width; col++ {
				ch, _, style, _ := screen.GetContent(col, y+row)
				fg, _, attrs := style.Decompose()
				if ch == prefix && fg != tcell.ColorDefault && attrs&tcell.AttrBold != 0 && attrs&tcell.AttrDim == 0 {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("missing highlighted %c in row %d", prefix, row)
			}
		}
	}
	checkPrefixes(2)
	a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	if a.modal != nil || a.busy || !a.workingFiles.marked["selected"] {
		t.Fatal("cancel must preserve marks without running absorb")
	}
	a.record(jj.Result{Args: []string{"jj", "--no-pager", "--color=never", "absorb", "--", "selected"}, Stderr: "Nothing changed.\n"})
	if !strings.Contains(a.entries[0].details, absorbHint) {
		t.Fatal("command log should explain why edits stayed in @")
	}
	a.resultPopup("Absorb completed", "Moved edits\n  \x1b[1m\x1b[38;5;5mqp\x1b[0mstuvwx \x1b[1m\x1b[38;5;4mab\x1b[0mc12345")
	checkPrefixes(1)
	if a.modal.overlayHeight == 0 || !strings.HasPrefix(a.modal.heading(), "Absorb completed · Esc Back") {
		t.Fatalf("unexpected result popup: %s", a.modal.heading())
	}
	if a.keys(tcell.NewEventKey(tcell.KeyEsc, 0, 0)) != nil || a.modal != nil || a.screen.GetFocus() != a.view(files) {
		t.Fatal("Esc must return to Files")
	}
}

func TestAmendFilesRequiresMarksAndSingleParent(t *testing.T) {
	a := &app{footer: textView(), focus: files}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.snapshot.Files = []jj.File{{Path: "selected", Status: "M"}}
	a.snapshot.Changes = []jj.Change{{ID: "wc", Working: true, Parents: []string{"one", "two"}}}
	a.bindings = a.defaultBindings()
	if a.keys(tcell.NewEventKey(tcell.KeyRune, 'a', 0)) != nil || a.message != "Mark files with Space first" {
		t.Fatal("Amend must require marked files")
	}
	a.workingFiles.marked["selected"] = true
	a.keys(tcell.NewEventKey(tcell.KeyRune, 'a', 0))
	if a.working || a.modal != nil || !strings.Contains(a.message, "exactly one parent") {
		t.Fatal("amend must reject ambiguous merge parent")
	}
}

func TestFileEditorGuards(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "file"), []byte("contents"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("file", filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(dir, "linked-dir")); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, status string
		valid        bool
	}{
		{"file", "M", true}, {"file", "!", true}, {"file", "D", false},
		{"missing", "M", false}, {"link", "M", false}, {"linked-dir/file", "M", false},
		{"../file", "M", false}, {dir + "/file", "M", false}, {"./file", "M", false},
		{".", "M", false}, {".jj/repo", "M", false},
	} {
		err := editableFile(dir, jj.File{Path: tt.name, Status: tt.status})
		if (err == nil) != tt.valid {
			t.Errorf("editableFile(%q, %q): %v", tt.name, tt.status, err)
		}
	}
	wc := jj.Change{ID: "working", Working: true}
	a := &app{focus: files, footer: textView(), runner: jj.Runner{Root: dir}, snapshot: jj.Snapshot{Changes: []jj.Change{wc}}}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.views = [global]panel{preview: textView(), status: textView(), files: a.workingFiles.list, bookmarks: listView(false), changes: revisionListView(), history: listView(false)}
	b := a.workingFiles
	b.rows = []fileRow{{path: "file", file: jj.File{Path: "file", Status: "M"}}}
	b.list.AddItem("file", "", 0, nil)
	a.editFile(true)
	if !strings.Contains(a.message, "conflicted") {
		t.Fatalf("merge normal file: %s", a.message)
	}
	a.snapshot.Stale = true
	a.editFile(false)
	if !strings.Contains(a.message, "stale") {
		t.Fatalf("stale workspace: %s", a.message)
	}
	a.snapshot.Stale = false
	a.focus = changes
	a.revisionFiles[changes] = b
	b.revision = jj.Change{ID: "historical"}
	a.editFile(false)
	if !strings.Contains(a.message, "press e") {
		t.Fatalf("historical file: %s", a.message)
	}
	b.rows[0].file = jj.File{}
	b.rows[0].members = []string{"file"}
	a.editFile(false)
	if !strings.Contains(a.message, "directory") {
		t.Fatalf("directory: %s", a.message)
	}
	bindings := a.defaultBindings()
	for _, scope := range []pane{files, revisionBrowser, workspaceBrowser} {
		for _, key := range []string{"E", "M"} {
			found := false
			for _, binding := range bindings {
				if binding.scope == scope && binding.key == key {
					found = true
				}
			}
			if found != (scope != workspaceBrowser) {
				t.Errorf("binding %s scope %d: %v", key, scope, found)
			}
		}
	}
}

func TestCustomFileInput(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "jj.toml"))
	if err := os.WriteFile(filepath.Join(dir, "jj.toml"), []byte("[user]\nname='Test'\nemail='test@example.invalid'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "repo")
	if out, err := exec.Command("jj", "git", "init", repo).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	path := "a [file]; name.txt"
	if err := os.WriteFile(filepath.Join(repo, path), []byte("tracked"), 0600); err != nil {
		t.Fatal(err)
	}
	runner, err := jj.Open(repo)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	a := &app{runner: runner, snapshot: snapshot, screen: tview.NewApplication().SetScreen(tcell.NewSimulationScreen("")), pages: tview.NewPages(), footer: textView(), previewView: textView(), focus: changes, source: files}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.workingFiles = a.newFileBrowser(files, "No files")
	a.views[files] = a.workingFiles.list
	a.log = a.views[changes].(*styledList)
	a.screen.SetRoot(a.pages, true)
	finished := make(chan error, 1)
	go func() { finished <- a.screen.Run() }()
	defer func() {
		a.screen.Stop()
		if err := <-finished; err != nil {
			t.Error(err)
		}
	}()
	c := config.Command{Label: "File", Scope: "global", Mode: "capture", Argv: []string{"printf", "%s", "{path}"}, Inputs: []config.CommandInput{{Name: "path", Title: "Choose file", Type: "file"}}}
	a.screen.QueueUpdateDraw(func() { a.custom(c) })
	deadline := time.Now().Add(5 * time.Second)
	for {
		done := false
		a.screen.QueueUpdateDraw(func() { done = !a.working })
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("file picker timed out")
		}
		time.Sleep(time.Millisecond)
	}
	a.screen.QueueUpdateDraw(func() {
		if a.modal == nil || a.modal.title != "Choose file" || a.modal.overlayHeight == 0 || len(a.modal.shown) != 1 || a.modal.shown[0].title != path {
			t.Error("file picker did not load tracked repository-relative path")
			return
		}
		a.modal.query = "name"
		a.renderMenu()
		a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
		if a.modal == nil || a.modal.title != "Run File?" || a.modal.rows[2].title != jj.Shell([]string{"printf", "%s", path}) {
			t.Error("file input was not kept as one literal argv value")
			return
		}
		a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
		if a.modal != nil || a.busy {
			t.Error("cancel must not execute file command")
		}
	})
}

func TestRevisionFileDiscardAndRestorePicker(t *testing.T) {
	for _, p := range []pane{changes, bookmarks} {
		a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: p, source: p}
		for i := range a.views {
			a.views[i] = listView(false)
		}
		c := jj.Change{ID: "destination", Change: "destination-change", Parents: []string{"parent"}}
		a.snapshot.Changes = []jj.Change{{ID: "source", Change: "source-change"}, c}
		b := a.newFileBrowser(p, "No files")
		b.revision = c
		b.entries = []jj.File{{Path: "one", Status: "M"}, {Path: "two", Status: "M"}}
		b.render()
		b.marked["two"] = true
		a.revisionFiles[p] = b
		a.bindings = a.defaultBindings()
		if a.keys(tcell.NewEventKey(tcell.KeyRune, 'd', 0)) != nil || a.modal == nil || a.modal.title != "Discard selected changes?" || a.modal.view.GetCurrentItem() != 0 {
			t.Fatal("discard must open default-Cancel confirmation")
		}
		if a.modal.rows[3].title != "one" {
			t.Fatal("discard must target highlighted file, not marked files")
		}
		a.closeMenu()
		if a.keys(tcell.NewEventKey(tcell.KeyRune, 'g', 0)) != nil || a.modal == nil || a.modal.targetPick == nil || a.modal.overlayHeight == 0 {
			t.Fatal("restore must open shared revision overlay")
		}
		a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
		if a.modal == nil || a.modal.title != "Restore selected paths?" || a.modal.view.GetCurrentItem() != 0 || a.modal.rows[4].title != "one" {
			t.Fatal("restore must confirm highlighted path and picked source")
		}
		a.closeMenu()
		b.revision.Immutable = true
		a.discardFile()
		if a.modal != nil {
			t.Fatal("immutable discard allowed")
		}
		b.revision.Immutable = false
		b.tree = true
		a.discardFile()
		if a.modal != nil {
			t.Fatal("discard in full tree allowed")
		}
	}
}

func TestFileRangeDirectorySelection(t *testing.T) {
	a := &app{focus: files, source: files, busy: true, footer: textView(), previewView: textView()}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	b := a.newFileBrowser(files, "No files")
	a.workingFiles = b
	b.entries = []jj.File{{Path: "dir/one"}, {Path: "dir/two"}, {Path: "other"}}
	b.render()
	b.list.SetCurrentItem(1)
	a.keys(tcell.NewEventKey(tcell.KeyRune, 'v', 0))
	if len(b.marked) != 2 || !b.marked["dir/one"] || !b.marked["dir/two"] {
		t.Fatalf("directory range did not mark members: %v", b.marked)
	}
	a.keys(tcell.NewEventKey(tcell.KeyHome, 0, 0))
	if len(b.marked) != 3 {
		t.Fatal("root range did not include all files")
	}
	a.keys(tcell.NewEventKey(tcell.KeyDown, 0, 0))
	if len(b.marked) != 2 || b.marked["other"] {
		t.Fatal("shrinking root range did not remove only range-added files")
	}
}

func TestReviewCollapsedDirectory(t *testing.T) {
	a := &app{source: files, focus: preview, previewView: textView(), footer: textView()}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.views[preview] = a.previewView
	b := a.newFileBrowser(files, "No files")
	a.workingFiles, a.reviewList = b, b.list
	b.entries = []jj.File{{Path: "a"}, {Path: "dir/sub/new", Source: "old"}, {Path: "dir/z"}}
	b.collapsed["dir"] = true
	b.render()
	b.list.SetCurrentItem(2)
	a.previewView.SetText("diff --git a/a b/a\n+one\ndiff --git a/old b/dir/sub/new\n+two\ndiff --git a/dir/z b/dir/z")
	a.previewFiles, a.previewHunks = patchHeaders(a.previewView.GetText(true))
	a.followReviewFile()
	if a.textSelection[preview].cursor != 2 || !b.collapsed["dir"] {
		t.Fatal("review should jump to the first nested change without expanding the folder")
	}
}

func TestPreviewFileNavigation(t *testing.T) {
	a := &app{focus: preview, previewView: textView().SetDynamicColors(true), footer: textView(),
		previewText: "Change: abcd\n\n[green]diff --git a/a b/a[-]\n@@ -1 +1 @@\n+needle\n@@ -20 +20 @@\n+diff --git fake\ndiff --git a/b b/b\nBinary files differ\ndiff --git a/c b/c\n@@ -2 +2 @@\n+needle"}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.views[preview] = a.previewView
	a.bindings = a.defaultBindings()
	a.previewView.SetRect(0, 0, 80, 7)
	a.renderText(preview)
	a.previewFiles, a.previewHunks = patchHeaders(a.previewView.GetText(true))
	press := func(ch rune, line int, title string) {
		t.Helper()
		a.keys(tcell.NewEventKey(tcell.KeyRune, ch, 0))
		a.titles()
		if got := a.textSelection[preview].cursor; got != line || !strings.Contains(a.previewView.GetTitle(), title) {
			t.Fatalf("%c: line %d title %q, want line %d containing %q", ch, got, a.previewView.GetTitle(), line, title)
		}
	}
	press('j', 3, "File 1/3 · Hunk 1/3")
	press('n', 7, "File 2/3")
	if strings.Contains(a.previewView.GetTitle(), "Hunk") {
		t.Fatal("binary file inherited a hunk")
	}
	press('n', 9, "File 3/3")
	press('j', 10, "File 3/3 · Hunk 3/3")
	press('n', 2, "File 1/3")
	press('p', 9, "File 3/3")
	a.setFilter(preview, "needle")
	press('n', 11, "Hunk 3/3 /needle")
	press('p', 4, "Hunk 1/3 /needle")
	press('N', 11, "Hunk 3/3 /needle")
	a.keys(tcell.NewEventKey(tcell.KeyEsc, 0, 0))
	press('p', 7, "File 2/3")
}

func TestPreviewHunkNavigation(t *testing.T) {
	view := textView().SetDynamicColors(true).SetText("diff --git a/f b/f\n--- a/f\n+++ b/f\n[aqua]@@ -1 +1 @@[-]\n-old\n+@@ -fake\n@@ -30 +30 @@\n-old\n+new")
	view.SetRect(0, 0, 40, 4)
	a := &app{focus: preview, previewView: view}
	a.previewFiles, a.previewHunks = patchHeaders(view.GetText(true))
	a.views[preview] = view
	press := func(key tcell.Key, ch rune, want int) {
		t.Helper()
		a.keys(tcell.NewEventKey(key, ch, 0))
		if got := a.textSelection[preview].cursor; got != want {
			t.Fatalf("%v %q: cursor %d, want %d", key, ch, got, want)
		}
	}
	press(tcell.KeyRune, 'j', 3)
	if row, col := view.GetScrollOffset(); row != 2 || col != 0 {
		t.Fatalf("hunk not near top: %d,%d", row, col)
	}
	press(tcell.KeyRune, 'j', 6)
	press(tcell.KeyRune, 'j', 3)
	press(tcell.KeyRune, 'k', 6)
	press(tcell.KeyRune, 'k', 3)
	press(tcell.KeyDown, 0, 4)
	press(tcell.KeyRune, 'k', 3)
	press(tcell.KeyRune, 'v', 3)
	press(tcell.KeyRune, 'j', 4)
	press(tcell.KeyRune, 'k', 3)
}
