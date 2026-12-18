package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"lj/internal/config"
	"lj/internal/jj"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestLocalBookmarksWorkingCopyRoot(t *testing.T) {
	a := &app{refs: listView(false), previewView: textView(), source: bookmarks, busy: true, snapshot: jj.Snapshot{
		Changes:   []jj.Change{{ID: "working", Working: true}},
		Bookmarks: []jj.Ref{{Name: "ahead", Target: "a"}, {Name: "far", Target: "b"}, {Name: "near", Target: "c"}},
	}}
	a.renderRefs()
	if got, _ := a.refs.GetItemText(1); got != "ahead" {
		t.Fatalf("bookmark rows should render before distances arrive: %q", got)
	}
	a.bookmarkDistances[0] = map[string]jj.RefDistance{"a": {Ahead: 1}, "b": {Behind: 3}, "c": {Behind: 1}}
	a.renderRefs()
	if !a.workingCopyRow() || a.ref().Name != "" || a.selectedRevision().ID != "working" || a.refs.GetItemCount() != 4 {
		t.Fatal("working copy is not a separate selectable row")
	}
	for i, want := range []string{"@  Working copy", "   └─ [green]near[-] [aqua]@-1[-]", "ahead [aqua]@+1[-]", "far [aqua]@-3[-]"} {
		if got, _ := a.refs.GetItemText(i); got != want {
			t.Errorf("row %d = %q, want %q", i, got, want)
		}
	}
	a.refs.SetCurrentItem(1)
	a.renderRefs()
	if a.ref().Name != "near" {
		t.Fatal("refresh lost the selected bookmark")
	}
	a.refs.SetCurrentItem(3)
	a.renderRefs()
	if a.ref().Name != "far" || a.refsShown[1].Name != "near" {
		t.Fatal("refresh must preserve a non-nearest selection without moving the nearest bookmark")
	}
	a.filters[bookmarks] = "near"
	a.renderRefs()
	if a.workingCopyRow() || a.refs.GetItemCount() != 1 || a.ref().Name != "near" {
		t.Fatal("bookmark filtering did not hide the nonmatching root")
	}
}

func TestConflictedBookmarkLabel(t *testing.T) {
	a := &app{refs: listView(false), busy: true, snapshot: jj.Snapshot{
		Bookmarks: []jj.Ref{{Name: "main", Conflict: true}},
	}}
	a.renderRefs()
	label, _ := a.refs.GetItemText(0)
	if label != tview.Escape("main [conflict]") {
		t.Fatalf("conflicted bookmark label = %q", label)
	}
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(60, 5)
	a.refs.SetRect(0, 0, 60, 5)
	a.refs.Draw(screen)
	var rendered strings.Builder
	for y := 0; y < 5; y++ {
		for x := 0; x < 60; x++ {
			ch, _, _, _ := screen.GetContent(x, y)
			rendered.WriteRune(ch)
		}
	}
	if !strings.Contains(rendered.String(), "main [conflict]") {
		t.Fatalf("conflict label not visible: %q", rendered.String())
	}
}

func TestBookmarkListFilterShortcut(t *testing.T) {
	a := &app{focus: bookmarks, refs: listView(false), loadingPreview: true, screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), snapshot: jj.Snapshot{
		Changes: []jj.Change{{ID: "working", Working: true}},
	}}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.views[bookmarks] = a.refs
	a.bindings = a.defaultBindings()
	a.renderRefs()
	if !a.workingCopyRow() {
		t.Fatal("expected working-copy row")
	}
	if a.keys(tcell.NewEventKey(tcell.KeyCtrlS, 0, 0)) != nil || a.modal == nil || a.modal.title != "Filter commits" {
		t.Fatal("Ctrl+S on the working-copy row did not open filtering immediately")
	}
	if a.refHistory != nil || a.afterRead != nil || a.focus != bookmarks {
		t.Fatal("opening the filter changed the underlying bookmark view")
	}
}

func TestLocalBookmarksMarkTrackingWithoutDuplicateRows(t *testing.T) {
	a := &app{refs: listView(false), snapshot: jj.Snapshot{Bookmarks: []jj.Ref{
		{Name: "topic", Target: "abcd"},
		{Name: "topic", Remote: "origin", Target: "efab", Tracked: true},
		{Name: "local", Target: "abcd"},
		{Name: "local", Remote: "git", Target: "same", Tracked: true},
	}}, bookmarkDistances: [2]map[string]jj.RefDistance{
		{"abcd": {Behind: 3}},
		{"efab": {Ahead: 1, Behind: 2}},
	}}
	a.renderRefs()
	if got := a.refs.GetItemCount(); got != 2 {
		t.Fatalf("got %d local rows, want 2", got)
	}
	ahead, behind := 2, 1
	a.upstreamDistances = map[string][]jj.UpstreamDistance{"topic": {{Remote: "origin", Ahead: [2]*int{&ahead, &ahead}, Behind: [2]*int{&behind, &behind}}}}
	a.renderRefs()
	first, _ := a.refs.GetItemText(0)
	second, _ := a.refs.GetItemText(1)
	if !strings.Contains(first, "tracked") || !strings.HasSuffix(first, " [yellow::d][tracked [aqua::-]@-3[yellow::d]][-::-] origin [aqua]↑2 ↓1[-]") || second != "local [aqua]@-3[-]" {
		t.Fatalf("unexpected local labels: %q, %q", first, second)
	}
	for _, tc := range []struct {
		ahead, behind int
		badge         string
	}{
		{8, 0, " origin [aqua]↑8[-]"},
		{0, 2, " origin [aqua]↓2[-]"},
		{0, 0, ""},
	} {
		ahead, behind = tc.ahead, tc.behind
		a.renderRefs()
		label, _ := a.refs.GetItemText(0)
		if !strings.HasSuffix(label, " [yellow::d][tracked [aqua::-]@-3[yellow::d]][-::-]"+tc.badge) {
			t.Fatalf("upstream %d/%d: %q", ahead, behind, label)
		}
	}
	a.bookmarkDistances[0]["abcd"] = jj.RefDistance{}
	a.renderRefs()
	first, _ = a.refs.GetItemText(0)
	second, _ = a.refs.GetItemText(1)
	if first != "topic [yellow::d][tracked[][-::-]" || second != "local" {
		t.Fatalf("zero distance should show only tracking: %q, %q", first, second)
	}
	a.tab = 1
	a.renderRefs()
	if len(a.refsShown) != 1 || a.refsShown[0].Remote != "origin" {
		t.Fatalf("tracked remote must remain available in the Remote tab: %+v", a.refsShown)
	}
	label, _ := a.refs.GetItemText(0)
	if !strings.HasPrefix(label, "topic@origin") || !strings.HasSuffix(label, " [yellow::d][tracked [aqua::-]@+1/-2[yellow::d]][-::-]") {
		t.Fatalf("missing diverged distance: %q", label)
	}
}

func TestRemoteBookmarkNameOrder(t *testing.T) {
	a := &app{refs: listView(false), tab: 1, busy: true, snapshot: jj.Snapshot{Bookmarks: []jj.Ref{{Name: "zebra", Remote: "origin", Target: "z"}, {Name: "alpha", Remote: "upstream", Target: "a"}, {Name: "alpha", Remote: "origin", Target: "b"}}}}
	a.renderRefs()
	if len(a.refsShown) != 3 || a.refsShown[0].Name != "alpha" || a.refsShown[0].Remote != "origin" || a.refsShown[1].Remote != "upstream" || a.refsShown[2].Name != "zebra" {
		t.Fatalf("remote bookmark order: %+v", a.refsShown)
	}
}

func TestBookmarkRenameAndRemoval(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: bookmarks}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.refs = a.views[bookmarks].(*styledList)
	a.refs.AddItem("topic", "", 0, nil)
	a.refsShown = []jj.Ref{{Name: "topic[one]", Target: "abc123"}}
	a.bindings = a.defaultBindings()
	if a.keys(tcell.NewEventKey(tcell.KeyRune, 'r', 0)) != nil || a.input == nil {
		t.Fatal("r must rename a bookmark")
	}
	field := a.input.(*tview.InputField)
	if field.GetText() != "topic[one]" || field.GetLabel() != "" {
		t.Fatal("rename must use the shared input form with the current name")
	}
	field.InputHandler()(tcell.NewEventKey(tcell.KeyEsc, 0, 0), nil)
	if a.keys(tcell.NewEventKey(tcell.KeyRune, 'R', 0)) != nil || a.modal == nil || !strings.HasPrefix(a.modal.title, "Rebase ") {
		t.Fatal("R must rebase the bookmark branch")
	}
	a.closeMenu()
	selectRow := func(row int) {
		a.modal.view.SetCurrentItem(row)
		a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
	}
	for i, verb := range []string{"Delete", "Forget"} {
		if a.keys(tcell.NewEventKey(tcell.KeyRune, 'd', 0)) != nil || a.modal == nil || a.modal.overlayHeight == 0 {
			t.Fatal("d must open a centered remove overlay")
		}
		if a.modal.view.GetCurrentItem() != 0 || a.modal.rows[0].title != "Cancel" {
			t.Fatal("removal must default to Cancel")
		}
		selectRow(i + 1)
		if a.modal.title != verb+" Bookmark?" || a.modal.view.GetCurrentItem() != 0 || a.modal.rows[1].title != verb+" Bookmark" {
			t.Fatal("removal requires an explicit final confirmation")
		}
		if a.modal.rows[2].title != "Bookmark: topic[one]" || !strings.Contains(a.modal.rows[3].title, "remote") {
			t.Fatal("confirmation must identify bookmark and remote effects")
		}
		selectRow(0)
		if a.modal != nil || a.busy || a.screen.GetFocus() != a.refs {
			t.Fatal("Cancel must restore focus without mutation")
		}
	}
	for _, tab := range []int{1, 2} {
		a.tab = tab
		a.removeBookmark()
		if a.modal != nil {
			t.Fatal("bookmark removal must not operate on remotes or tags")
		}
	}
	a.tab = 0
	a.refsShown = []jj.Ref{{}}
	a.removeBookmark()
	if a.modal != nil {
		t.Fatal("working-copy row must not offer bookmark removal")
	}
}

func TestBookmarkAncestryGraph(t *testing.T) {
	a := &app{refs: listView(false), source: bookmarks, busy: true, previewView: textView()}
	a.snapshot.Changes = []jj.Change{{ID: "wc", Working: true}}
	a.snapshot.Bookmarks = []jj.Ref{{Name: "left", Target: "left"}, {Name: "right", Target: "right"}, {Name: "unrelated", Target: "other"}}
	a.snapshot.BookmarkGraph = []jj.Change{
		{ID: "wc", Working: true, GraphHeader: "@  "},
		{ID: "left", GraphHeader: "○  ", GraphDetail: "│ ○\n│ ~\n"},
		{ID: "right", GraphHeader: "│ ○  "},
		{ID: "abcdef1234567890", IDPrefix: "abc", Change: "qponmlkjihgfedcb", ChangePrefix: "qpo", GraphHeader: "├─╯ ", Description: "shared ancestor"},
		{ID: "other", GraphHeader: "○  "},
	}
	a.renderRefs()
	var text strings.Builder
	for i := 0; i < a.refs.GetItemCount(); i++ {
		label, _ := a.refs.GetItemText(i)
		text.WriteString(label + "\n")
		if a.refsShown[i].Name == "right" {
			a.refs.SetCurrentItem(i)
		}
	}
	for _, want := range []string{"Working copy", "left", "right", "Branch point", "unrelated"} {
		if !strings.Contains(text.String(), want) {
			t.Fatalf("graph missing %q: %s", want, text.String())
		}
	}
	for _, unwanted := range []string{"shared ancestor", "Enter: History", "elided revisions"} {
		if strings.Contains(text.String(), unwanted) {
			t.Fatalf("bookmark view contains commit-level detail %q", unwanted)
		}
	}
	for _, tc := range []struct{ prefix, want string }{{"qpo", "qponmlkj"}, {"qponmlkjih", "qponmlkjih"}} {
		a.snapshot.BookmarkGraph[3].ChangePrefix = tc.prefix
		a.renderRefs()
		found := false
		for i := range a.refsShown {
			label, _ := a.refs.GetItemText(i)
			if strings.Contains(label, "Branch point") {
				plain := tview.NewTextView().SetDynamicColors(true).SetText(label).GetText(true)
				if !strings.HasSuffix(plain, "Branch point "+tc.want) {
					t.Fatalf("branch point ID = %q, want %q", plain, tc.want)
				}
				found = true
			}
		}
		if !found {
			t.Fatal("branch point row missing")
		}
	}
	a.renderRefs()
	if a.ref().Name != "right" || a.workingCopyRow() {
		t.Fatal("graph refresh lost selected bookmark")
	}
	a.filters[bookmarks] = "unrelated"
	a.renderRefs()
	if len(a.refsShown) != 1 || a.ref().Name != "unrelated" {
		t.Fatal("search must find unrelated bookmarks without graph noise")
	}
}

func TestBookmarkGraphWorkingCopyLink(t *testing.T) {
	for _, multiple := range []bool{false, true} {
		a := &app{refs: listView(false), busy: true, source: bookmarks, previewView: textView()}
		a.snapshot.Changes = []jj.Change{{ID: "wc", Working: true}}
		a.snapshot.Bookmarks = []jj.Ref{{Name: "main", Target: "base"}}
		a.bookmarkDistances[0] = map[string]jj.RefDistance{"base": {Behind: 2}}
		a.snapshot.BookmarkGraph = []jj.Change{
			{ID: "wc", Working: true, GraphHeader: "@  ", GraphDetail: "╷\n"},
			{ID: "base", GraphHeader: "○  ", GraphDetail: "│\n~\n"},
		}
		want := []string{"@ Working copy", "╰─○ main @-2"}
		if multiple {
			a.snapshot.Bookmarks = append(a.snapshot.Bookmarks, jj.Ref{Name: "older", Target: "older"}, jj.Ref{Name: "divergent", Target: "other"})
			a.bookmarkDistances[0]["older"] = jj.RefDistance{Behind: 5}
			a.bookmarkDistances[0]["other"] = jj.RefDistance{Ahead: 3, Behind: 4}
			a.snapshot.BookmarkGraph[1].GraphDetail = "│\n"
			a.snapshot.BookmarkGraph = append(a.snapshot.BookmarkGraph,
				jj.Change{ID: "other", GraphHeader: "\x1b[36m╷\x1b[0m ○  ", GraphDetail: "╷ ╭─╯\n"},
				jj.Change{ID: "older", GraphHeader: "○  ", GraphDetail: "│\n~\n"})
			want = append(want, "  │ ○ divergent @+3/-4", "  │ ╭─╯", "  ○ older @-5")
		}
		a.renderRefs()
		if a.refs.GetItemCount() != len(want) {
			t.Fatalf("multiple=%t: got %d rows, want %d", multiple, a.refs.GetItemCount(), len(want))
		}
		screen := tcell.NewSimulationScreen("")
		if err := screen.Init(); err != nil {
			t.Fatal(err)
		}
		defer screen.Fini()
		screen.SetSize(80, 10)
		a.refs.SetBorder(false)
		a.refs.SetRect(0, 0, 80, 10)
		a.refs.Draw(screen)
		for y, expected := range want {
			var line strings.Builder
			for x := 0; x < 80; x++ {
				r, _, _, _ := screen.GetContent(x, y)
				line.WriteRune(r)
			}
			if got := strings.TrimRight(line.String(), " "); got != expected {
				t.Errorf("multiple=%t row %d = %q, want %q", multiple, y, got, expected)
			}
		}
		_, _, workingStyle, _ := screen.GetContent(2, 0)
		workingColor, _, _ := workingStyle.Decompose()
		_, _, bookmarkStyle, _ := screen.GetContent(4, 1)
		bookmarkColor, _, _ := bookmarkStyle.Decompose()
		if workingColor != tcell.ColorGreen || bookmarkColor != workingColor {
			t.Fatalf("working copy color %v, nearest bookmark color %v", workingColor, bookmarkColor)
		}
		if multiple {
			for _, row := range []int{2, 4} {
				_, _, style, _ := screen.GetContent(6, row)
				color, _, _ := style.Decompose()
				if color == workingColor {
					t.Fatal("older or divergent bookmark inherited working-copy color")
				}
			}
		}
		a.refs.SetCurrentItem(1)
		a.renderRefs()
		if a.ref().Name != "main" {
			t.Fatal("connector rows lost bookmark selection on refresh")
		}
	}
}

func TestBookmarkTitle(t *testing.T) {
	a := &app{tab: 1, remote: "[red]"}
	got := a.bookmarkTitle()
	if !strings.Contains(got, "Bookmarks - [green]Remotes[-] - Tags") {
		t.Fatalf("active tab not highlighted: %q", got)
	}
	view := tview.NewTextView().SetDynamicColors(true).SetText(got)
	if visible, want := view.GetText(true), "[3]─Bookmarks - Remotes - Tags · [red]"; visible != want {
		t.Fatalf("visible title = %q, want %q", visible, want)
	}
}

func TestBookmarkResume(t *testing.T) {
	runner, cmd := historyTestRepo(t)
	cmd("describe", "-m", "base")
	cmd("bookmark", "create", "base")
	cmd("new", "-m", "reserved")
	cmd("new", "base")
	path := filepath.Join(runner.Root, "draft")
	if err := os.WriteFile(path, []byte("unfinished"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd("status")
	draft, err := jj.Lookup(runner.Changes("@"))
	if err != nil {
		t.Fatal(err)
	}
	cmd("new", "base", "-m", "other branch")
	cmd("bookmark", "create", "other")
	cmd("new", "-m", "other draft")
	cmd("new", "other")
	snapshot, _, err := runner.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	a, _, run := historyTestApp(t, runner, snapshot)
	open := func(name string) {
		t.Helper()
		run(func() {
			a.focus, a.source = bookmarks, bookmarks
			a.renderRefs()
			i := slices.IndexFunc(a.refsShown, func(r jj.Ref) bool { return r.Name == name })
			if i < 0 {
				t.Errorf("missing bookmark %s", name)
				return
			}
			a.refs.SetCurrentItem(i)
			a.keys(tcell.NewEventKey(tcell.KeyRune, ' ', 0))
		})
	}
	pick := func(prefix string, count int) {
		t.Helper()
		run(func() {
			if a.modal == nil || len(a.modal.rows) != count || a.modal.view.GetCurrentItem() != 0 || a.modal.rows[0].title != "Cancel" {
				t.Errorf("unexpected checkout options for %s: %s", prefix, a.message)
				return
			}
			i := slices.IndexFunc(a.modal.rows, func(row item) bool { return strings.HasPrefix(row.title, prefix) })
			if i < 0 {
				t.Errorf("missing option %s", prefix)
				return
			}
			a.modal.view.SetCurrentItem(i)
			a.modal.view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), nil)
		})
	}
	open("base")
	pick("Resume (edited)", 4)
	if c, err := jj.Lookup(runner.Changes("@")); err != nil || c.ID != draft.ID {
		t.Fatalf("did not resume draft: %v %s", err, c.ID)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "unfinished" {
		t.Fatal("missing draft contents")
	}
	open("base")
	pick("Resume (empty)", 3)
	if c, err := jj.Lookup(runner.Changes("@")); err != nil || c.Description != "reserved" {
		t.Fatal("did not resume empty change")
	}
	open("base")
	pick("Start new", 3)
	fresh, err := jj.Lookup(runner.Changes("@"))
	if err != nil || fresh.ID == draft.ID || !slices.Equal(fresh.Parents, draft.Parents) || fresh.Description != "" {
		t.Fatal("did not start a fresh change on base")
	}
	open("base")
	cmd("bookmark", "create", "claimed", "-r", draft.ID)
	pick("Resume (edited)", 4)
	if c, err := jj.Lookup(runner.Changes("@")); err != nil || c.ID != fresh.ID {
		t.Fatal("resumed a change that gained a bookmark during confirmation")
	}
}

func TestCreateBookmarkInputLayout(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: bookmarks}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.snapshot.Changes = []jj.Change{{ID: "working", Change: "working-change", Working: true, Description: "Bookmark target"}}
	a.createRef()
	field, ok := a.input.(*tview.InputField)
	if !ok || field.GetLabel() != "" {
		t.Fatal("bookmark must use the shared metadata input form")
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
	for _, want := range []string{"Create Bookmark", "Target (@):", "Bookmark target", "Name:"} {
		if !strings.Contains(rendered.String(), want) {
			t.Fatalf("bookmark form is missing %q", want)
		}
	}
	field.InputHandler()(tcell.NewEventKey(tcell.KeyEsc, 0, 0), nil)
	if a.input != nil || a.busy {
		t.Fatal("cancel must close the form without mutation")
	}
}

func TestBookmarkHistoryMarksAndDiffShortcut(t *testing.T) {
	h := &changeHistory{list: revisionListView(), entries: []jj.Change{
		{ID: "head", Change: "new", Parents: []string{"base"}, GraphHeader: "○  new", GraphDetail: "├─╮  newest"},
		{ID: "base", Change: "old", Parents: []string{"parent"}, GraphHeader: "│ ○  old", GraphDetail: "│ │  oldest"},
	}}
	a := &app{focus: bookmarks, source: bookmarks, refHistory: h, footer: textView(), previewView: textView(), busy: true}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.renderBookmarkHistory()
	a.bindings = a.defaultBindings()
	c := config.Command{Label: "Review", Scope: "changes", Key: "<c-7>", Argv: []string{"review", "{diff_base}", "{diff_head}"}}
	a.loadCommands([]config.Command{c})
	assertArgs := func(command config.Command, want ...string) {
		t.Helper()
		if got, ok := a.customArgs(command); !ok || !slices.Equal(got, want) {
			t.Fatalf("customArgs = %v, %t; want %v", got, ok, want)
		}
	}
	assertArgs(c, "review", "base", "head")
	h.list.SetCurrentItem(1)
	press := func(key tcell.Key, r rune, mod tcell.ModMask) {
		t.Helper()
		if a.keys(tcell.NewEventKey(key, r, mod)) != nil {
			t.Fatalf("key %v %q not handled", key, r)
		}
	}
	press(tcell.KeyRune, ' ', 0)
	press(tcell.KeyRune, 'K', 0)
	if label, _ := h.list.GetItemText(0); !strings.HasPrefix(label, markedChangePrefix) || len(h.marked) != 2 || len(a.markedChanges) != 0 {
		t.Fatalf("history marks = %v; Changes marks = %v; row = %q", h.marked, a.markedChanges, label)
	}
	assertArgs(c, "review", "base", "head")
	assertArgs(config.Command{Argv: []string{"review", "{change_ids}"}}, "review", "new", "old")
	a.busy = false
	a.loadingPreview = true
	press(tcell.KeyRune, '7', tcell.ModCtrl)
	if a.afterRead == nil {
		t.Fatal("Ctrl+7 did not queue the history diff while Preview was loading")
	}
	press(tcell.KeyEsc, 0, 0)
	if a.afterRead != nil || len(h.marked) == 0 {
		t.Fatal("Esc must cancel queued command before clearing marks")
	}
	press(tcell.KeyEsc, 0, 0)
	if len(h.marked) != 0 || a.refHistory != h {
		t.Fatal("Esc did not clear marks while staying in history")
	}
}

func TestBackwardBookmarkConfirmation(t *testing.T) {
	a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: bookmarks}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.refs = a.views[bookmarks].(*styledList)
	validated := false
	a.confirmBackwardBookmark(jj.Ref{Name: "example"}, jj.Change{ID: "new", Change: "new-change"}, jj.Change{ID: "old", Change: "old-change"}, func() error { validated = true; return nil })
	if a.modal == nil || a.modal.title != "Allow backwards move of example?" || a.modal.view.GetCurrentItem() != 0 || a.modal.rows[0].title != "Cancel" {
		t.Fatal("backwards move must default to Cancel")
	}
	if a.modal.rows[1].title != "Move bookmark with --allow-backwards" {
		t.Fatal("confirmation must disclose backwards override")
	}
	if !strings.Contains(a.modal.rows[2].search, "new") || !strings.Contains(a.modal.rows[3].search, "old") {
		t.Fatal("source and destination must be visible")
	}
	a.closeMenu()
	if validated || a.busy || a.screen.GetFocus() != a.refs {
		t.Fatal("cancel must not start a move")
	}
}
