package ui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"lj/internal/jj"
)

func (a *app) ref() jj.Ref {
	if i := a.refs.GetCurrentItem(); i >= 0 && i < len(a.refsShown) {
		return a.refsShown[i]
	}
	return jj.Ref{}
}

func (a *app) workingCopyRow() bool {
	if a.tab != 0 || len(a.refsShown) == 0 {
		return false
	}
	r := a.ref()
	if r.Name != "" {
		return false
	}
	if len(a.snapshot.BookmarkGraph) != 0 && a.filters[bookmarks] == "" {
		return r.Target != "" && r.Target == a.snapshot.Working().ID
	}
	return a.refs.GetCurrentItem() == 0
}

type changeHistory struct {
	changesMinimized bool
	ref              jj.Ref
	list             *styledList
	entries, shown   []jj.Change
	query            string
	marked           map[string]bool
	filter           *commitFilter
	historyLimit     int
}

func revisionListView() *styledList {
	list := listView(false)
	list.revisions = true
	list.SetDrawFunc(func(_ tcell.Screen, x, y, width, height int) (int, int, int, int) {
		width, height = max(0, width-2), max(0, height-2)
		if count := list.GetItemCount(); count != 0 {
			offset, horizontal := list.GetOffset()
			_, detail := list.GetItemText(list.GetCurrentItem())
			visible := height
			if detail != "" {
				visible /= 2
			}
			list.SetOffset(min(offset, max(0, count-visible)), horizontal)
		}
		return x + 1, y + 1, width, height
	})
	return list
}

func selectedChange(list *styledList, rows []jj.Change) jj.Change {
	if i := list.GetCurrentItem(); i >= 0 && i < len(rows) {
		return rows[i]
	}
	return jj.Change{}
}

func (a *app) change() jj.Change { return selectedChange(a.log, a.changesShown) }

func (a *app) changeInPane(p pane) jj.Change {
	if p == bookmarks && a.refHistory != nil {
		return selectedChange(a.refHistory.list, a.refHistory.shown)
	}
	return a.change()
}
func literal(hay, needle string) bool {
	return strings.Contains(strings.ToLower(hay), strings.ToLower(needle))
}
func matchesChange(c jj.Change, q string) bool {
	return strings.HasPrefix(c.ID, strings.ToLower(q)) || strings.HasPrefix(c.Change, strings.ToLower(q)) || literal(c.Description, q)
}
func (a *app) renderRefs() {
	selected := a.lastRef[a.tab]
	selectedTarget := ""
	if a.tab == 0 && a.ref().Name == "" {
		selectedTarget = a.ref().Target
	}
	if r := a.ref(); r.Name != "" || a.workingCopyRow() {
		selected = r.Key()
		a.lastRef[a.tab] = selected
	}
	a.refs.SetChangedFunc(nil)
	a.refs.Clear()
	a.refsShown = nil
	rows := a.snapshot.Bookmarks
	if a.tab == 1 {
		rows = slices.Clone(rows)
		slices.SortStableFunc(rows, func(a, b jj.Ref) int {
			if order := strings.Compare(a.Name, b.Name); order != 0 {
				return order
			}
			return strings.Compare(a.Remote, b.Remote)
		})
	}
	var distances map[string]jj.RefDistance
	if a.tab < len(a.bookmarkDistances) {
		distances = a.bookmarkDistances[a.tab]
	}
	if a.tab == 2 {
		rows = a.snapshot.Tags
	}
	tracked := make(map[string]bool)
	if a.tab == 0 {
		for _, r := range rows {
			if r.Remote != "" && r.Remote != "git" && r.Tracked {
				tracked[r.Name] = true
			}
		}
	}
	localTags := make(map[[2]string][]jj.Ref)
	if a.tab == 2 {
		for _, r := range rows {
			if r.Remote == "" && r.Target != "" && !r.Conflict {
				localTags[[2]string{r.Name, r.Target}] = nil
			}
		}
		for _, r := range rows {
			key := [2]string{r.Name, r.Target}
			if _, ok := localTags[key]; ok && r.Remote != "" && r.Remote != "git" && !r.Conflict {
				localTags[key] = append(localTags[key], r)
			}
		}
	}
	query := a.filters[bookmarks]
	root := a.tab == 0 && a.snapshot.Working().ID != "" && literal("@  Working copy", query)
	nearest := -1
	if root {
		a.refsShown = append(a.refsShown, jj.Ref{})
		a.refs.AddItem("@  Working copy"+a.followLabel(), "", 0, nil)
		wc := a.snapshot.Working()
		best := -1
		for i, r := range rows {
			if r.Remote != "" || r.Conflict || r.Target == "" {
				continue
			}
			if r.Target == wc.ID {
				nearest = i
				break
			}
			if d, ok := distances[r.Target]; ok && d.Ahead == 0 && (best < 0 || d.Behind < best) {
				nearest, best = i, d.Behind
			}
		}
	}
	const trackedLabel = " [tracked]"
	selectedIndex := 0
	for i := range rows {
		index := i
		if nearest >= 0 {
			switch {
			case i == 0:
				index = nearest
			case i <= nearest:
				index = i - 1
			}
		}
		r := rows[index]
		if r.Remote == "git" || a.tab == 0 && r.Remote != "" || a.tab == 1 && (r.Remote == "" || a.remote != "" && r.Remote != a.remote) {
			continue
		}
		remotes, merged := localTags[[2]string{r.Name, r.Target}]
		if merged && r.Remote != "" && !r.Conflict {
			continue
		}
		label := r.Display()
		if r.Conflict {
			label += " [conflict]"
		} else if r.Target == "" {
			label += " [missing]"
		}
		if a.tab == 0 && tracked[r.Name] || r.Remote != "" && r.Tracked {
			label += trackedLabel
		}
		isSelected := r.Key() == selected
		matchesRemote := false
		if r.Remote != "" {
			remotes = nil
		}
		for _, remote := range remotes {
			label += " @" + remote.Remote
			if remote.Tracked {
				label += trackedLabel
			}
			isSelected = isSelected || remote.Key() == selected
			matchesRemote = matchesRemote || literal(remote.Display(), query)
		}
		if !matchesRemote && !literal(label, query) {
			continue
		}
		distance := ""
		if d, ok := distances[r.Target]; a.tab != 2 && ok && !r.Conflict {
			switch {
			case d.Ahead > 0 && d.Behind > 0:
				distance = fmt.Sprintf("@+%d/-%d", d.Ahead, d.Behind)
			case d.Ahead > 0:
				distance = fmt.Sprintf("@+%d", d.Ahead)
			case d.Behind > 0:
				distance = fmt.Sprintf("@-%d", d.Behind)
			}
		}
		if isSelected {
			selectedIndex = len(a.refsShown)
		}
		a.refsShown = append(a.refsShown, r)
		label = tview.Escape(jj.Clean(label))
		if a.tab == 0 && !r.Conflict && r.Target != "" && nearest >= 0 && r.Target == rows[nearest].Target {
			name := tview.Escape(jj.Clean(r.Display()))
			label = "[green]" + name + "[-]" + strings.TrimPrefix(label, name)
		}
		badge := " " + badgeTag() + tview.Escape("[tracked]") + "[-::-]"
		if distance != "" && strings.Contains(label, tview.Escape(trackedLabel)) {
			badge = " " + badgeTag() + "[tracked [aqua::-]" + distance + badgeTag() + "][-::-]"
			distance = ""
		}
		label = strings.ReplaceAll(label, tview.Escape(trackedLabel), badge)
		if distance != "" {
			label += " [aqua]" + distance + "[-]"
		}
		if a.tab == 0 && !r.Conflict && r.Target != "" {
			for _, upstream := range a.upstreamDistances[r.Name] {
				counts := ""
				for i, count := range [][2]*int{upstream.Ahead, upstream.Behind} {
					if value := formatCount(count); value != "0" {
						counts += " " + []string{"↑", "↓"}[i] + value
					}
				}
				if counts != "" {
					label += " " + tview.Escape(jj.Clean(upstream.Remote)) + " [aqua]" + strings.TrimSpace(counts) + "[-]"
				}
			}
		}
		if index == nearest {
			label = "   └─ " + label
		}
		a.refs.AddItem(label, "", 0, nil)
	}
	if len(a.refsShown) == 0 {
		a.refs.AddItem("No matching refs", "", 0, nil)
	}
	if a.tab == 0 && len(a.snapshot.BookmarkGraph) > 0 && query == "" {
		selectedIndex = a.renderBookmarkGraph(selectedIndex, selectedTarget)
	}
	a.refs.SetCurrentItem(selectedIndex)
	a.refs.SetChangedFunc(func(int, string, string, rune) { a.requestPreview() })
}
func (a *app) renderBookmarkGraph(selectedIndex int, selectedTarget string) int {
	rows := append([]jj.Ref(nil), a.refsShown...)
	labels := make([]string, len(rows))
	ancestor := ""
	for i := range rows {
		labels[i], _ = a.refs.GetItemText(i)
		if strings.HasPrefix(labels[i], "   └─ ") {
			ancestor = rows[i].Target
		}
		labels[i] = strings.TrimPrefix(labels[i], "   └─ ")
	}
	graph := a.snapshot.BookmarkGraph
	indent := ""
	if len(graph) > 1 && graph[0].Working && ancestor != "" && graph[1].ID == ancestor {
		indent = "  "
	}
	selected := jj.Ref{}
	if selectedIndex < len(rows) {
		selected = rows[selectedIndex]
	}
	a.refs.Clear()
	a.refsShown = nil
	used := make(map[int]bool)
	current, restored := 0, false
	add := func(r jj.Ref, label string) {
		if !restored && (r == selected || selected.Name == "" && r.Name == "" && r.Target != "" && r.Target == selectedTarget) {
			current, restored = len(a.refsShown), true
		}
		a.refsShown = append(a.refsShown, r)
		a.refs.AddItem(label, "", 0, nil)
	}
	for n, node := range graph {
		nodeRef := jj.Ref{Target: node.ID, Change: node.Change, IDPrefix: node.IDPrefix, ChangePrefix: node.ChangePrefix}
		prefix := strings.TrimSuffix(ansiMarkup(strings.ReplaceAll(node.GraphHeader, "╷", "│")), " ")
		if node.Working {
			add(nodeRef, prefix+"[green]Working copy[-]"+a.followLabel())
		} else {
			prefix = indent + prefix
			if indent != "" && n == 1 {
				prefix = "╰─" + strings.TrimPrefix(prefix, indent)
			}
		}
		found := false
		for i, r := range rows {
			if r.Name != "" && r.Target == node.ID {
				add(r, prefix+labels[i])
				used[i], found = true, true
			}
		}
		if !node.Working && !found {
			change, _ := revisionLabels(node, true)
			add(nodeRef, prefix+"[gray]Branch point[-] "+change)
		}
		for _, line := range strings.Split(strings.TrimSuffix(node.GraphDetail, "\n"), "\n") {
			if strings.ContainsAny(line, "╭╮╰╯├┤┬┴┼/\\+-") && !strings.Contains(line, "~") {
				add(nodeRef, indent+ansiMarkup(strings.ReplaceAll(line, "╷", "│")))
			}
		}
	}
	for i, r := range rows {
		if r.Name != "" && !used[i] {
			add(r, labels[i])
		}
	}
	return current
}

func formatCount(count [2]*int) string {
	if count[0] == nil {
		return "?"
	}
	if count[1] != nil && *count[0] == *count[1] {
		return fmt.Sprint(*count[0])
	}
	return fmt.Sprintf("%d+", *count[0])
}

func revisionLabels(c jj.Change, short bool) (change, commit string) {
	return revisionID(c.Change, c.ChangePrefix, "fuchsia", short),
		revisionID(c.ID, c.IDPrefix, "blue", short)
}

func revisionID(id, prefix, color string, short bool) string {
	if short {
		id = id[:min(len(id), max(8, len(prefix)))]
	}
	if prefix == "" || !strings.HasPrefix(id, prefix) {
		return id
	}
	return "[" + color + "::b]" + prefix + "[-::-]" + id[len(prefix):]
}
func changeRowLabels(c jj.Change, refs string, graph bool) (string, string) {
	label := "  " + changeLabelWithRefs(c, refs)
	if graph && c.GraphHeader != "" {
		return "  " + ansiMarkup(c.GraphHeader), "  " + ansiMarkup(c.GraphDetail)
	}
	return label, ""
}

func changeLabel(c jj.Change) string { return changeLabelWithRefs(c, "") }

func shortRevisionIDs(c jj.Change) string {
	change, commit := revisionLabels(c, true)
	return change + " " + commit
}

func changeLabelWithRefs(c jj.Change, refs string) string {
	mark := "  "
	if c.Working {
		mark = "@ "
	}
	if c.Conflict {
		mark += "! "
	}
	desc := jj.Clean(c.Description)
	if desc == "" {
		desc = "(no description)"
	}
	if refs != "" {
		refs = "[fuchsia::b]" + tview.Escape(jj.Clean(refs)) + "[-::-] "
	}
	return mark + shortRevisionIDs(c) + "  " + refs + tview.Escape(desc)
}
func revisionRefNames(snapshot jj.Snapshot, includeRemoteTags bool) map[string][]string {
	names := make(map[string][]string)
	for _, r := range snapshot.Bookmarks {
		if r.Target != "" && !r.Conflict && r.Remote != "git" {
			names[r.Target] = append(names[r.Target], r.Display())
		}
	}
	for _, r := range snapshot.Tags {
		if r.Target != "" && !r.Conflict && r.Remote != "git" && (includeRemoteTags || r.Remote == "") {
			names[r.Target] = append(names[r.Target], r.Display())
		}
	}
	return names
}

func (a *app) jumpToWorkingCopy() {
	wc := a.snapshot.Working()
	if wc.ID == "" {
		a.warn("No working-copy change")
		return
	}
	a.operationLog.active = false
	a.revisionFiles[changes] = nil
	a.filters[changes] = ""
	a.commitFilter = nil
	a.minimized[changes] = false
	a.foldedAt, a.foldedCount, a.foldedChanges = "", 0, nil
	a.changesShown = a.renderChangeList(a.log, a.snapshot.Changes, changes, "", wc.Change)
	a.setFocus(changes)
}

func (a *app) revisionMarks(p pane) *map[string]bool {
	if p == bookmarks {
		return &a.refHistory.marked
	}
	return &a.markedChanges
}

func (a *app) revisionList(p pane) (*styledList, []jj.Change) {
	if p == bookmarks {
		return a.refHistory.list, a.refHistory.shown
	}
	return a.log, a.changesShown
}

func (a *app) markedChangeRows(p pane) []jj.Change {
	entries, marks := a.historyEntries(p), *a.revisionMarks(p)
	var rows []jj.Change
	for _, c := range entries {
		if marks[c.ID] {
			rows = append(rows, c)
		}
	}
	return rows
}

func (a *app) toggleChangeMark() {
	a.changeRangeAdded = nil
	list, shown := a.revisionList(a.focus)
	marks := a.revisionMarks(a.focus)
	i := list.GetCurrentItem()
	if i >= 0 && i < len(shown) {
		setChangeMark(list, marks, i, shown[i].ID, !(*marks)[shown[i].ID])
		a.titles()
	}
}

func (a *app) markChangeRange(delta int) {
	list, shown := a.revisionList(a.focus)
	marks := a.revisionMarks(a.focus)
	i := list.GetCurrentItem()
	if i < 0 || i >= len(shown) {
		return
	}
	next := min(max(i+delta, 0), len(shown)-1)
	if a.changeRangeAdded == nil || i != a.changeRangeCursor {
		a.changeRangeAnchor = i
		a.changeRangeAdded = make(map[int]bool)
	}
	lo, hi := min(a.changeRangeAnchor, next), max(a.changeRangeAnchor, next)
	for row := range a.changeRangeAdded {
		if row < lo || row > hi {
			setChangeMark(list, marks, row, shown[row].ID, false)
			delete(a.changeRangeAdded, row)
		}
	}
	for row := lo; row <= hi; row++ {
		if !(*marks)[shown[row].ID] {
			setChangeMark(list, marks, row, shown[row].ID, true)
			a.changeRangeAdded[row] = true
		}
	}
	a.changeRangeCursor = next
	list.SetCurrentItem(next)
	a.titles()
}

const loadMoreHistoryLabel = "[aqua]...more (L)...[-]"

const markedChangePrefix = "* "

func highlightChange(label string) string {
	return markedChangePrefix + label[2:]
}

func setChangeMark(list *styledList, marks *map[string]bool, i int, id string, marked bool) {
	label, secondary := list.GetItemText(i)
	if marked {
		if *marks == nil {
			*marks = make(map[string]bool)
		}
		if !(*marks)[id] {
			list.SetItemText(i, highlightChange(label), secondary)
		}
		(*marks)[id] = true
	} else if (*marks)[id] {
		delete(*marks, id)
		label = "  " + strings.TrimPrefix(label, markedChangePrefix)
		list.SetItemText(i, label, secondary)
	}
}

func foldHistory(entries []jj.Change, selected string) ([]string, int) {
	byID := make(map[string]jj.Change, len(entries))
	children := make(map[string]int)
	for _, c := range entries {
		byID[c.ID] = c
		for _, parent := range c.Parents {
			children[parent]++
		}
	}
	hidden := make(map[string]bool)
	current := byID[selected]
	for len(current.Parents) == 1 {
		parent, ok := byID[current.Parents[0]]
		if !ok || hidden[parent.ID] || parent.ID == selected || len(parent.Parents) != 1 || children[parent.ID] != 1 {
			break
		}
		hidden[parent.ID] = true
		current = parent
	}
	if len(hidden) == 0 && len(current.Parents) == 1 {
		start := slices.IndexFunc(entries, func(c jj.Change) bool { return c.ID == selected })
		end := slices.IndexFunc(entries, func(c jj.Change) bool { return c.ID == current.Parents[0] })
		if start >= 0 && end > start+1 {
			connected := map[string]bool{current.Parents[0]: true}
			for i := end - 1; i > start; i-- {
				c := entries[i]
				if len(c.Parents) == 0 || slices.ContainsFunc(c.Parents, func(id string) bool { return !connected[id] }) {
					break
				}
				connected[c.ID] = true
			}
			if len(connected) == end-start {
				delete(connected, current.Parents[0])
				hidden = connected
			}
		}
	}
	var ids []string
	for _, c := range entries {
		if !hidden[c.ID] {
			ids = append(ids, c.ID)
		}
	}
	return ids, len(hidden)
}

func (a *app) toggleHistoryFold() {
	selectedID, folded := a.change().ID, a.foldedAt
	if a.deferAction("Fold history", func() bool { return a.change().ID == selectedID && a.foldedAt == folded }, a.toggleHistoryFold) {
		return
	}
	if a.filters[changes] != "" || a.commitFilter != nil {
		a.warn("Clear filters before folding history")
		return
	}
	if a.foldedAt != "" {
		a.foldedAt, a.foldedCount, a.foldedChanges = "", 0, nil
		a.renderChanges()
		a.titles()
		return
	}
	selected := a.change()
	ids, count := foldHistory(a.snapshot.Changes, selected.ID)
	if count == 0 {
		a.warn("No revisions to fold before the branch junction")
		return
	}
	a.backgroundNamed("Folding history", func() func() {
		result := a.runner.HistoryGraph(ids)
		entries, err := jj.DecodeHistory(result)
		return func() {
			a.record(result)
			if err != nil {
				a.warn("Could not fold history; see command log")
				return
			}
			a.foldedAt, a.foldedCount, a.foldedChanges = selected.ID, count, entries
			a.renderChanges()
			a.titles()
		}
	})
}

func (a *app) renderChanges() {
	sel := a.lastChange
	if c := a.change(); c.Change != "" {
		sel = c.Change
		a.lastChange = sel
	}
	if a.squashFocus != "" {
		sel = a.squashFocus
		a.squashFocus = ""
	}
	entries := a.historyEntries(changes)
	if a.commitFilter != nil {
		a.foldedAt, a.foldedCount, a.foldedChanges = "", 0, nil
	}
	if a.foldedAt != "" && a.filters[changes] == "" && a.commitFilter == nil {
		entries = a.foldedChanges
	}
	a.changesShown = a.renderChangeList(a.log, entries, changes, a.filters[changes], sel)
}

func (a *app) renderBookmarkHistory() {
	h := a.refHistory
	h.shown = a.renderChangeList(h.list, a.historyEntries(bookmarks), bookmarks, h.query, selectedChange(h.list, h.shown).Change)
}

func (a *app) renderChangeList(list *styledList, entries []jj.Change, p pane, query, sel string) []jj.Change {
	a.changeRangeAdded = nil
	marks := *a.revisionMarks(p)
	list.SetChangedFunc(nil)
	list.Clear()
	graph := query == "" && slices.ContainsFunc(entries, func(c jj.Change) bool { return c.GraphHeader != "" })
	list.ShowSecondaryText(graph && !(p == changes && a.compactChanges))
	var shown []jj.Change
	refs := revisionRefNames(a.snapshot, false)
	i := 0
	for _, c := range entries {
		names := strings.Join(refs[c.ID], " ")
		if !matchesChange(c, query) && !literal(names, query) {
			continue
		}
		if c.Change == sel {
			i = len(shown)
		}
		shown = append(shown, c)
		label, secondary := changeRowLabels(c, names, graph)
		if p == changes && c.ID == a.foldedAt && a.filters[changes] == "" && a.commitFilter == nil {
			label = label[:2] + "[yellow]+[-] " + label[2:]
			label += fmt.Sprintf(" [yellow]~ %d folded · → expand[-]", a.foldedCount)
		}
		if marks[c.ID] {
			label = highlightChange(label)
		}
		list.AddItem(label, secondary, 0, nil)
	}
	if len(shown) == 0 {
		list.AddItem("No matching changes", "", 0, nil)
	}
	if a.canLoadMoreHistory(p) {
		list.AddItem(loadMoreHistoryLabel, "", 0, nil)
	}
	list.SetCurrentItem(i)
	list.SetChangedFunc(func(row int, _ string, _ string, _ rune) {
		if p == a.focus && row != a.changeRangeCursor {
			a.changeRangeAdded = nil
		}
		if a.source == p {
			a.requestPreview()
		}
	})
	return shown
}
func (a *app) selectedRevision() jj.Change {
	if b := a.revisionFiles[a.source]; b != nil {
		return b.revision
	}
	switch a.source {
	case files:
		if a.workspacesActive {
			w := a.workspace()
			return jj.Change{ID: w.ID, Change: w.Change, IDPrefix: w.IDPrefix, ChangePrefix: w.ChangePrefix}
		}
		return a.snapshot.Working()
	case changes:
		return a.change()
	case bookmarks:
		if a.refHistory != nil {
			return a.changeInPane(bookmarks)
		}
		if a.workingCopyRow() {
			return a.snapshot.Working()
		}
	}
	return a.ref().Revision()
}

func (a *app) reviewPatch() {
	if b := a.browser(a.focus); b != nil {
		if _, ok := b.row(); !ok {
			a.warn("Select a file or directory to review")
			return
		}
	}
	if a.selectedRevision().ID == "" {
		a.warn("Select a change to review")
		return
	}
	a.reviewList = a.view(a.focus)
	a.reviewPath = ""
	a.setFocus(preview)
}

func (a *app) showChangeSummary() {
	a.reviewList = nil
	a.diff = false
	a.setFocus(preview)
}

func previewHeader(c jj.Change) string {
	change, commit := revisionLabels(c, false)
	return "Change: " + change + "\nCommit: " + commit + "\n\n"
}
func (a *app) previewBrowser() *fileBrowser {
	if a.reviewList != nil {
		return nil
	}
	return a.browser(a.source)
}

func (a *app) requestPreview() {
	if a.picking != nil {
		return
	}
	a.loadNativeLogs()
	revision := a.selectedRevision()
	id := revision.ID
	var path jj.File
	b := a.previewBrowser()
	isFile := b != nil
	hasFile := true
	if isFile {
		path, hasFile = b.file()
	}
	if id == "" || !hasFile {
		a.requested = ""
		a.previewFiles, a.previewHunks = nil, nil
		a.previewText = "No unambiguous revision selected"
		if isFile {
			a.previewText = "Select a file to preview"
			if row, ok := b.row(); ok && row.directory() {
				name := tview.Escape(jj.Clean(row.path)) + "/"
				if row.path == "." {
					name = "All changes"
				}
				a.previewText = fmt.Sprintf("%s\n%d files · %d marked\n\np reviews the full patch. Enter toggles the directory. Space marks or unmarks its files.", name, len(row.members), markedCount(row.members, b.marked))
			}
		}
		a.renderText(preview)
		return
	}
	treeFile := isFile && b.tree
	_, filtered := a.historySplit()
	diff := a.diff || filtered
	key := fmt.Sprintf("%s:%t:%t:%t:%q", id, diff, isFile, treeFile, path.Path)
	if a.requested == key {
		if !a.loadingPreview {
			a.followReviewFile()
		}
		return
	}
	a.reviewPath = ""
	header := previewHeader(revision)
	a.previewFiles, a.previewHunks = nil, nil
	a.previewText = header + "Loading preview…"
	a.renderText(preview)
	if a.working || a.busy || a.quitting {
		return
	}
	a.requested = key
	a.loadingPreview = true
	a.backgroundNamed("Loading preview", func() func() {
		var result jj.Result
		if treeFile {
			result = a.runner.Read(jj.ShowFile(id, path.Path)...)
		} else if isFile || diff {
			args := []string{"diff", "--git", "-r", id}
			if isFile {
				args = jj.FileDiff(id, path)
			}
			result = a.runner.ReadColor(append([]string{"--config=colors.\"diff token\".underline=false"}, args...)...)
		} else {
			result = a.runner.ShowSummary(id)
		}
		return func() {
			a.loadingPreview = false
			a.record(result)
			current := a.selectedRevision()
			browser := a.previewBrowser()
			fileChanged := browser != b
			if browser != nil {
				f, ok := browser.file()
				fileChanged = fileChanged || !ok || f != path || browser.tree != treeFile
			}
			_, filteredNow := a.historySplit()
			if current.ID != id || (a.diff || filteredNow) != diff || fileChanged {
				a.requested = ""
				return
			}
			body := result.Stdout
			if result.Err != nil {
				body = result.Stderr
				if body == "" {
					body = "Preview failed"
				}
			}
			body = filePreviewMarkup(body, path, treeFile, result.Err != nil)
			if result.Err != nil || isFile || diff {
				body = previewHeader(current) + body
			}
			a.previewText = body
			a.textMatch[preview] = 0
			a.renderText(preview)
			if result.Err == nil && (isFile || diff) && !treeFile && path.Status != "!" {
				a.previewFiles, a.previewHunks = patchHeaders(a.previewView.GetText(true))
				a.previewWorking = current.Working
				if a.filter(preview) == "" {
					a.textSelection[preview] = textSelection{}
				}
				a.followReviewFile()
			}
		}
	})
}

func filePreviewMarkup(body string, file jj.File, tree, failed bool) string {
	if failed {
		return tview.Escape(jj.Clean(body))
	}
	if file.Status == "!" {
		return conflictMarkup(body)
	}
	if tree {
		return tview.Escape(jj.Clean(body))
	}
	return ansiMarkup(body)
}

func conflictMarkup(body string) string {
	lines := strings.Split(jj.Clean(body), "\n")
	inside, diff := false, false
	section := "green"
	for i, line := range lines {
		color, bold := "", false
		switch {
		case strings.HasPrefix(line, "<<<<<<<"):
			inside, diff, section = true, false, "green"
			color, bold = "yellow", true
		case inside && strings.HasPrefix(line, ">>>>>>>"):
			inside, diff = false, false
			color, bold = "yellow", true
		case inside && strings.HasPrefix(line, "%%%%%%%"):
			diff = true
			color, bold = "aqua", true
		case inside && strings.HasPrefix(line, `\\\\\\\`):
			color, bold = "aqua", true
		case inside && strings.HasPrefix(line, "+++++++"):
			diff, section = false, "green"
			color, bold = "green", true
		case inside && (strings.HasPrefix(line, "-------") || strings.HasPrefix(line, "|||||||")):
			diff, section = false, "red"
			color, bold = "red", true
		case inside && strings.HasPrefix(line, "======="):
			diff, section = false, "aqua"
			color, bold = "aqua", true
		case inside && diff:
			if strings.HasPrefix(line, "+") {
				color = "green"
			} else if strings.HasPrefix(line, "-") {
				color = "red"
			}
		case inside:
			color = section
		}
		lines[i] = tview.Escape(line)
		if color != "" {
			attrs := ""
			if bold {
				attrs = "::b"
			}
			lines[i] = "[" + color + attrs + "]" + lines[i] + "[-::-]"
		}
	}
	return strings.Join(lines, "\n")
}

var ansiStyle = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func ansiMarkup(text string) string {
	var escaped strings.Builder
	start := 0
	for _, style := range ansiStyle.FindAllStringIndex(text, -1) {
		escaped.WriteString(tview.Escape(jj.Clean(text[start:style[0]])))
		escaped.WriteString(text[style[0]:style[1]])
		start = style[1]
	}
	escaped.WriteString(tview.Escape(jj.Clean(text[start:])))
	return tview.TranslateANSI(escaped.String())
}

var snapshotSizeWarning = regexp.MustCompile(`(?m)^  .+: [^\n]+; the maximum size allowed is ([0-9.]+)([KMGT]?i?B) \([0-9]+ bytes\)$`)

func snapshotSizeSummary(s jj.Snapshot) string {
	if s.SnapshotFailed {
		return ""
	}
	matches := snapshotSizeWarning.FindAllStringSubmatch(s.Diagnostics, -1)
	if len(matches) == 0 {
		return ""
	}
	files := "files exceed"
	if len(matches) == 1 {
		files = "file exceeds"
	}
	limit := strings.TrimSuffix(matches[0][1], ".0") + " " + matches[0][2]
	return fmt.Sprintf("%d %s the current snapshot limit of %s", len(matches), files, limit)
}

func (a *app) renderText(p pane) {
	raw, v := a.previewText, a.previewView
	if p == status {
		raw, v = a.runner.Redact(a.statusText), a.statusView
		if a.snapshot.Stale {
			raw = "[yellow::b]Workspace is stale[-::-]\nPress [aqua::b]Shift+U[-::-] to update it."
		} else if summary := snapshotSizeSummary(a.snapshot); summary != "" {
			raw = "[yellow::b]" + summary + "[-::-]\n" + raw
		} else if a.snapshot.Diagnostics != "" {
			color, heading := "yellow", "Snapshot warning"
			if a.snapshot.SnapshotFailed {
				color, heading = "red", "Snapshot failed"
			}
			raw = "[" + color + "::b]" + heading + "[-::-]\n" + tview.Escape(a.runner.Redact(jj.Clean(a.snapshot.Diagnostics))) + "\n" + raw
		}
	}
	if log := a.nativeLog(p); log != nil {
		if p == changes {
			a.renderOperations()
			return
		}
		raw, v = log.text, log.view
	}
	v.SetText(raw)
	q := a.filter(p)
	a.matches[p] = nil
	if q == "" {
		v.ScrollToBeginning()
		return
	}
	a.matches[p] = findMatches(v.GetText(true), regexp.MustCompile(searchPattern(q)))
	a.showTextMatch(p, v)
}

type textMatchRange struct{ line, start, end int }

func searchPattern(query string) string {
	return "(?i)" + regexp.QuoteMeta(query)
}

func findMatches(text string, pattern *regexp.Regexp) []textMatchRange {
	var matches []textMatchRange
	for line, content := range strings.Split(text, "\n") {
		column, pos := 0, 0
		advance := func(to int) {
			for i, part := range strings.Split(content[pos:to], "\t") {
				if i > 0 {
					column += tview.TabSize - column%tview.TabSize
				}
				column += tview.TaggedStringWidth(tview.Escape(part))
			}
			pos = to
		}
		for _, match := range pattern.FindAllStringIndex(content, -1) {
			advance(match[0])
			start := column
			advance(match[1])
			matches = append(matches, textMatchRange{line, start, column})
		}
	}
	return matches
}

func (a *app) showTextMatch(p pane, view *tview.TextView) {
	n := len(a.matches[p])
	if n == 0 {
		a.warn("No matches")
		return
	}
	i := (a.textMatch[p]%n + n) % n
	a.textMatch[p] = i
	m := a.matches[p][i]
	_, _, width, height := view.GetInnerRect()
	column := 0
	if width > 0 && m.end > width {
		column = max(0, m.start-width/3)
	}
	text := view.GetText(true)
	lines := strings.Count(strings.TrimSuffix(text, "\n"), "\n") + 1
	row := min(max(0, m.line-height/3), max(0, lines-height))
	view.ScrollTo(row, column)
	a.textSelection[p] = textSelection{view: view, text: text, cursor: m.line, offset: row}
	a.notice(fmt.Sprintf("Match %d/%d  (n/N)", i+1, n))
}

func drawMatches(screen tcell.Screen, matches []textMatchRange, current, x, y, width, height, row, column int) {
	for i, m := range matches {
		if m.line < row {
			continue
		}
		if m.line >= row+height {
			break
		}
		for col := max(column, m.start); col < min(column+width, m.end); {
			xx, yy := x+col-column, y+m.line-row
			r, combining, style, cells := screen.GetContent(xx, yy)
			if i == current {
				style = style.Foreground(tcell.ColorBlack).Background(uiColors["search"]).Bold(true).Reverse(false)
			} else {
				style = style.Underline(true, uiColors["search"]).Bold(true)
			}
			screen.SetContent(xx, yy, r, combining, style)
			col += max(1, cells)
		}
	}
}

type textSelection struct {
	view           *tview.TextView
	text           string
	anchor, cursor int
	offset, column int
	active         bool
}

func (a *app) textCursor(view *tview.TextView) (*textSelection, int) {
	s := &a.textSelection[a.focus]
	text := view.GetText(true)
	last := max(0, len(strings.Split(strings.TrimSuffix(text, "\n"), "\n"))-1)
	row, _ := view.GetScrollOffset()
	if s.view != view || s.text != text || s.offset != row {
		*s = textSelection{view: view, text: text, cursor: min(max(row, 0), last), offset: row}
	}
	return s, last
}

func (a *app) moveTextCursor(view *tview.TextView, cursor int) {
	s, last := a.textCursor(view)
	s.cursor = min(max(cursor, 0), last)
	row, column := view.GetScrollOffset()
	_, _, _, height := view.GetInnerRect()
	height = max(1, height)
	if s.cursor < row {
		row = s.cursor
	} else if s.cursor >= row+height {
		row = max(0, s.cursor-height+1)
	}
	row = min(max(0, row), max(0, last-height+1))
	view.ScrollTo(row, column)
	s.offset = row
}

func (a *app) selectTextLines(view *tview.TextView, delta int) {
	s, _ := a.textCursor(view)
	if !s.active {
		s.anchor, s.active = s.cursor, true
	}
	a.moveTextCursor(view, s.cursor+delta)
}

func patchHeaders(text string) (files, hunks []int) {
	line := 0
	for content := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(content, "diff --git ") {
			files = append(files, line)
		} else if strings.HasPrefix(content, "@@ -") {
			hunks = append(hunks, line)
		}
		line++
	}
	return files, hunks
}

func (a *app) followReviewFile() {
	if a.reviewList == nil || a.filter(preview) != "" {
		return
	}
	b := a.browser(a.source)
	if b == nil {
		return
	}
	row, ok := b.row()
	if !ok || a.reviewPath == row.path {
		return
	}
	a.reviewPath = row.path
	text := a.previewView.GetText(true)
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	headers := make(map[string]bool)
	if row.path != "." {
		for _, f := range b.entries {
			if f.Path == row.path || row.directory() && strings.HasPrefix(f.Path, row.path+"/") {
				from := f.Path
				if f.Source != "" {
					from = f.Source
				}
				headers["diff --git a/"+from+" b/"+f.Path] = true
			}
		}
	}
	for _, line := range a.previewFiles {
		if row.path == "." || headers[lines[line]] {
			s := &a.textSelection[preview]
			*s = textSelection{view: a.previewView, text: text}
			a.jumpPreview(s, len(lines)-1, line)
			a.notice("")
			return
		}
	}
	a.warn("No patch for " + row.path)
}

func headerIndex(headers []int, line int) int {
	i, _ := slices.BinarySearch(headers, line+1)
	return max(0, i-1)
}

func (a *app) updatePreviewTitle() {
	cursor := a.textSelection[preview].cursor
	if row, _ := a.previewView.GetScrollOffset(); row != a.textSelection[preview].offset {
		cursor = row
	}
	i := headerIndex(a.previewFiles, cursor)
	title := fmt.Sprintf("[%d] Preview · File %d/%d", preview, i+1, len(a.previewFiles))
	if len(a.previewHunks) > 0 {
		h := headerIndex(a.previewHunks, cursor)
		if a.previewHunks[h] >= a.previewFiles[i] && a.previewHunks[h] <= cursor {
			title += fmt.Sprintf(" · Hunk %d/%d", h+1, len(a.previewHunks))
		}
	}
	if a.picking != nil {
		title += fmt.Sprintf(" · Lines marked: %d", a.workingFiles.markedLines())
	}
	q := a.filter(preview)
	if q != "" {
		title += " /" + q
	}
	stylePanel(a.previewView, title, a.focus == preview, q != "")
}

func (a *app) jumpPreview(s *textSelection, last, line int) {
	_, _, _, height := a.previewView.GetInnerRect()
	s.cursor = line
	s.offset = min(max(0, line-1), max(0, last+1-height))
	a.previewView.ScrollTo(s.offset, 0)
}

func (a *app) handleTextNavigation(key string) bool {
	if a.modal != nil {
		return false
	}
	view, ok := a.view(a.focus).(*tview.TextView)
	if !ok {
		return false
	}
	s, last := a.textCursor(view)
	if key == "v" {
		s.active = !s.active
		s.anchor = s.cursor
		return true
	}
	_, _, _, height := view.GetInnerRect()
	cursor := s.cursor
	if a.focus == preview && !s.active && len(a.previewHunks) > 0 && (key == "j" || key == "k") {
		i, onHeader := slices.BinarySearch(a.previewHunks, cursor)
		if key == "k" {
			i--
		} else if onHeader {
			i++
		}
		n := len(a.previewHunks)
		a.jumpPreview(s, last, a.previewHunks[(i+n)%n])
		return true
	}
	switch key {
	case "j", "↓":
		cursor++
	case "k", "↑":
		cursor--
	case "PgDn", "Ctrl+F", ".":
		cursor += max(1, height)
	case "PgUp", "Ctrl+B", ",":
		cursor -= max(1, height)
	case "Home", "g", "<":
		cursor = 0
	case "End", "G", ">":
		cursor = last
	default:
		return false
	}
	a.moveTextCursor(view, cursor)
	return true
}

func (a *app) drawTextSelection(screen tcell.Screen) {
	if a.modal != nil || a.input != nil {
		return
	}
	for p, matches := range a.matches {
		if len(matches) == 0 || !a.paneVisible(pane(p)) {
			continue
		}
		if v, ok := a.view(pane(p)).(*tview.TextView); ok {
			x, y, w, h := v.GetInnerRect()
			row, col := v.GetScrollOffset()
			defer drawMatches(screen, matches, a.textMatch[p], x, y, w, h, row, col)
		}
	}
	view, ok := a.view(a.focus).(*tview.TextView)
	if !ok {
		return
	}
	s, _ := a.textCursor(view)
	lo, hi := s.cursor, s.cursor
	if s.active {
		lo, hi = min(s.anchor, s.cursor), max(s.anchor, s.cursor)
	}
	x, y, width, height := view.GetInnerRect()
	offset, column := view.GetScrollOffset()
	if a.focus == preview && a.picking != nil {
		for line := offset; line < offset+height; line++ {
			marker := '✓'
			if h := a.picking.hunks[line]; h != nil && h.selected > 0 {
				if h.selected < h.total {
					marker = '◐'
				}
			} else if !a.picking.marked[line] {
				continue
			}
			for col := range width {
				r, combining, style, _ := screen.GetContent(x+col, y+line-offset)
				if col == 0 && column == 0 {
					r = marker
				}
				screen.SetContent(x+col, y+line-offset, r, combining, style.Background(markedBackground))
			}
		}
	}
	screenWidth, screenHeight := screen.Size()
	for row := max(lo-offset, 0); row <= min(hi-offset, height-1); row++ {
		_, background, _ := selectionStyle(true).Decompose()
		for col := max(x, 0); col < min(x+width, screenWidth); col++ {
			if y+row < 0 || y+row >= screenHeight {
				continue
			}
			r, combining, style, _ := screen.GetContent(col, y+row)
			screen.SetContent(col, y+row, r, combining, style.Background(background).Reverse(false))
		}
	}
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}
