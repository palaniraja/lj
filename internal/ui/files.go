package ui

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rivo/tview"
	"lj/internal/jj"
)

type fileRow struct {
	path    string
	file    jj.File
	members []string
}

func (r fileRow) directory() bool { return r.file.Path == "" }

type fileBrowser struct {
	revision          jj.Change
	tree, root        bool
	list              *styledList
	entries           []jj.File
	rows              []fileRow
	query, empty      string
	marked, collapsed map[string]bool
	partial           map[string]*pickedFile
	changed           func(int, string, string, rune)
}

func (a *app) newFileBrowser(p pane, empty string) *fileBrowser {
	return &fileBrowser{
		list: listView(false), empty: empty, root: p == files,
		marked: make(map[string]bool), collapsed: make(map[string]bool), partial: make(map[string]*pickedFile),
		changed: func(int, string, string, rune) {
			if a.source == p {
				a.requestPreview()
			}
		},
	}
}

func (b *fileBrowser) row() (fileRow, bool) {
	if i := b.list.GetCurrentItem(); i >= 0 && i < len(b.rows) {
		return b.rows[i], true
	}
	return fileRow{}, false
}

func (b *fileBrowser) file() (jj.File, bool) {
	r, ok := b.row()
	return r.file, ok && !r.directory()
}

func ancestorDirs(name string) []string {
	var dirs []string
	for i, c := range name {
		if c == '/' {
			dirs = append(dirs, name[:i])
		}
	}
	return dirs
}

func fileTree(files []jj.File, query string, collapsed map[string]bool) []fileRow {
	files = slices.Clone(files)
	slices.SortFunc(files, func(a, b jj.File) int { return strings.Compare(a.Path, b.Path) })
	members := map[string][]string{}
	for _, f := range files {
		for _, dir := range ancestorDirs(f.Path) {
			members[dir] = append(members[dir], f.Path)
		}
	}
	var rows []fileRow
	shown := map[string]bool{}
	for _, f := range files {
		if !literal(f.Path+" "+f.Source, query) {
			continue
		}
		hidden := false
		for _, dir := range ancestorDirs(f.Path) {
			if !shown[dir] {
				rows = append(rows, fileRow{path: dir, members: members[dir]})
				shown[dir] = true
			}
			if query == "" && collapsed[dir] {
				hidden = true
				break
			}
		}
		if !hidden {
			rows = append(rows, fileRow{path: f.Path, file: f, members: []string{f.Path}})
		}
	}
	return rows
}

func markedCount(paths []string, marked map[string]bool) int {
	count := 0
	for _, path := range paths {
		if marked[path] {
			count++
		}
	}
	return count
}

func fileStatusColor(status string) string {
	switch status {
	case "A":
		return "green"
	case "M":
		return "yellow"
	case "D", "!":
		return "red"
	case "R", "C":
		return "aqua"
	default:
		return "-"
	}
}

func fileLabel(row fileRow, marked map[string]bool, collapsed, root bool) string {
	indent := strings.Repeat("  ", strings.Count(row.path, "/"))
	if root && row.path != "." {
		indent += "  "
	}
	name := path.Base(row.path)
	if row.directory() {
		arrow := "▾"
		if collapsed {
			arrow = "▸"
		}
		indent += arrow + " "
		if row.path == "." {
			name = "All changes"
		} else {
			name += "/"
		}
	} else {
		if row.file.Source != "" {
			name = row.file.Source + " → " + name
		}
		if row.file.Status != "" {
			indent += "[" + fileStatusColor(row.file.Status) + "]" + tview.Escape(jj.Clean(row.file.Status)) + "[-] "
		}
	}
	name = tview.Escape(jj.Clean(name))
	switch n := markedCount(row.members, marked); {
	case n == 0:
		return indent + name
	case n == len(row.members):
		return indent + "[green::b]" + name + "[-::-]"
	default:
		return indent + "[yellow::b]" + name + "[-::-]"
	}
}

func (a *app) browser(p pane) *fileBrowser {
	switch p {
	case files:
		if a.workspacesActive {
			return nil
		}
		return a.workingFiles
	case changes, bookmarks:
		return a.revisionFiles[p]
	default:
		return nil
	}
}

func (a *app) openFileHistory() {
	p := a.focus
	b := a.browser(p)
	file, ok := b.file()
	if !a.removeWarning(ok, "Select a file to view its history") {
		return
	}
	destination := p
	filter := &commitFilter{kind: "File", value: file.Path}
	if p == files {
		destination = changes
	} else {
		filter.ref.Target = b.revision.ID
	}
	a.applyCommitFilter(destination, filter, func() bool {
		current, ok := b.file()
		return a.focus == p && a.view(p) == b.list && ok && current.Path == file.Path
	})
}

func (a *app) suspendFileView(origin, p pane) func() {
	browser, previous := a.revisionFiles[p], a.historyFilter(p)
	list, _ := a.revisionList(p)
	row, id := list.GetCurrentItem(), a.changeInPane(p).ID
	marks := *a.revisionMarks(p)
	fold, count, folded := a.foldedAt, a.foldedCount, a.foldedChanges
	*a.revisionMarks(p) = make(map[string]bool)
	a.revisionFiles[p] = nil
	operations := a.operationLog.active
	if p == changes {
		a.operationLog.active = false
	}
	query := a.filter(p)
	return func() {
		a.revisionFiles[p] = browser
		*a.revisionMarks(p) = marks
		if p == bookmarks {
			a.refHistory.filter, a.refHistory.query = previous, query
			a.renderBookmarkHistory()
		} else {
			a.operationLog.active = operations
			a.foldedAt, a.foldedCount, a.foldedChanges = fold, count, folded
			a.commitFilter, a.filters[p] = previous, query
			a.renderChanges()
		}
		a.requested = ""
		a.source = origin
		_, shown := a.revisionList(p)
		restoreHistoryRow(list, shown, id, row)
		a.setFocus(origin)
	}
}

func (a *app) resetRevisionFiles() {
	a.revisionFiles[a.focus] = nil
	a.setFocus(a.focus)
}

func (a *app) openWorkingFiles() {
	a.workspacesActive = false
	a.setFocus(files)
}

func (a *app) openRevisionFiles() { a.loadRevisionFiles(a.changeInPane(a.focus), false) }

func (a *app) loadRevisionFiles(c jj.Change, tree bool) {
	if c.ID == "" {
		a.warn("Select a change first")
		return
	}
	if a.deferAction("Open revision files", func() bool { return a.changeInPane(a.focus).ID == c.ID }, func() { a.loadRevisionFiles(c, tree) }) {
		return
	}
	p := a.focus
	previous := a.revisionFiles[p]
	a.backgroundNamed("Loading revision files", func() func() {
		var result jj.Result
		if tree {
			result = a.runner.TreeFiles(c.ID)
		} else {
			result = a.runner.Files(c.ID)
		}
		entries, err := jj.DecodeFiles(result)
		return func() {
			a.record(result)
			if a.focus != p || a.revisionFiles[p] != previous || a.changeInPane(p).ID != c.ID || a.modal != nil || a.input != nil {
				return
			}
			if err != nil {
				a.statusNotice("Could not load revision files; see command log", "red")
				return
			}
			a.showRevisionFiles(c, entries, tree)
		}
	})
}

func (a *app) showRevisionFiles(c jj.Change, entries []jj.File, tree bool) {
	p := a.focus
	if b := a.revisionFiles[p]; b == nil || b.revision.ID != c.ID {
		a.revisionFiles[p] = a.newFileBrowser(p, "No files in this view")
	}
	b := a.revisionFiles[p]
	b.revision, b.tree, b.entries = c, tree, entries
	clear(b.marked)
	b.render()
	a.setFocus(p)
}

func (b *fileBrowser) render() {
	current, _ := b.row()
	b.list.SetChangedFunc(nil)
	b.list.Clear()
	b.list.markedRows = make(map[int]bool)
	b.rows = fileTree(b.entries, b.query, b.collapsed)
	if b.root && len(b.rows) != 0 {
		root := fileRow{path: ".", members: make([]string, 0, len(b.entries))}
		for _, f := range b.entries {
			root.members = append(root.members, f.Path)
		}
		if b.query == "" && b.collapsed[root.path] {
			b.rows = b.rows[:0]
		}
		b.rows = slices.Insert(b.rows, 0, root)
	}
	selected := 0
	for i, row := range b.rows {
		b.list.markedRows[i] = markedCount(row.members, b.marked) > 0
		if row.path == current.path && row.directory() == current.directory() {
			selected = i
		}
		label := fileLabel(row, b.marked, b.query == "" && b.collapsed[row.path], b.root)
		if b.partial[row.path] != nil {
			label += " ◐"
			b.list.markedRows[i] = true
		}
		b.list.AddItem(label, "", 0, nil)
	}
	if len(b.rows) == 0 {
		label := b.empty
		if b.query != "" {
			label = "No matching files"
		}
		b.list.AddItem(label, "", 0, nil)
	}
	b.list.SetCurrentItem(selected)
	b.list.SetChangedFunc(b.changed)
}

func (a *app) toggleFile() {
	b := a.browser(a.focus)
	row, ok := b.row()
	if !ok {
		return
	}
	mark := markedCount(row.members, b.marked) != len(row.members)
	for _, name := range row.members {
		if mark {
			b.marked[name] = true
		} else {
			delete(b.marked, name)
		}
	}
	b.render()
	a.titles()
	a.requestPreview()
}

func (a *app) openFileRow() {
	b := a.browser(a.focus)
	row, ok := b.row()
	if !ok {
		return
	}
	if !row.directory() {
		a.setFocus(preview)
		return
	}
	if b.query != "" {
		a.warn("Clear search to collapse directories")
		return
	}
	if b.collapsed[row.path] {
		delete(b.collapsed, row.path)
	} else {
		b.collapsed[row.path] = true
	}
	b.render()
}

func workingSummary(s jj.Snapshot) string {
	counts := map[string]int{}
	for _, f := range s.Files {
		counts[f.Status]++
	}
	number := func(status string) string {
		return fmt.Sprintf("[%s]%d[-]", fileStatusColor(status), counts[status])
	}
	summary := fmt.Sprintf("%s added  %s modified  %s deleted\n%d renamed  %d copied", number("A"), number("M"), number("D"), counts["R"], counts["C"])
	if counts["!"] > 0 {
		summary = fmt.Sprintf("[red::b]%d conflicted files[-::-]\n", counts["!"]) + summary
	}
	return summary
}

func markedPaths(rows []jj.File, marked map[string]bool) []string {
	var paths []string
	seen := map[string]bool{}
	for _, f := range rows {
		if !marked[f.Path] {
			continue
		}
		for _, p := range f.Paths() {
			if !seen[p] {
				paths = append(paths, p)
				seen[p] = true
			}
		}
	}
	return paths
}

func (a *app) editFile(merge bool) {
	b := a.browser(a.focus)
	if b == nil {
		return
	}
	f, ok := b.file()
	if !a.removeWarning(ok, "Select a file, not a directory") {
		return
	}
	wc := a.snapshot.Working()
	if !a.removeWarning(!a.snapshot.Stale && wc.ID != "" && !wc.Immutable, "Working copy is stale, unavailable, or immutable") {
		return
	}
	if !a.removeWarning(a.focus == files || b.revision.ID == wc.ID, "Open this change as @ first: press e in Changes") {
		return
	}
	if !a.removeWarning(!merge || f.Status == "!", "Select a conflicted file to open the merge editor") {
		return
	}
	if err := editableFile(a.runner.Root, f); err != nil {
		a.warn(err.Error())
		return
	}
	editor := a.editors.Editor
	if merge {
		editor = a.editors.MergeEditor
	}
	check := func() error {
		current, err := a.lookup("@")
		if err != nil || current.ID != wc.ID || current.Immutable {
			return stale
		}
		return editableFile(a.runner.Root, f)
	}
	a.execute(true, true, check, nil, nil, "", jj.EditFile(wc.ID, f.Path, merge, editor))
}

func editableFile(root string, f jj.File) error {
	if f.Status == "D" {
		return fmt.Errorf("Cannot edit a deleted file")
	}
	name := filepath.FromSlash(f.Path)
	if name == "." || !filepath.IsLocal(name) || filepath.ToSlash(filepath.Clean(name)) != f.Path {
		return fmt.Errorf("Cannot edit an unsafe file path")
	}
	current := root
	for _, part := range strings.Split(name, string(filepath.Separator)) {
		if part == ".jj" || part == ".git" {
			return fmt.Errorf("Cannot edit repository metadata")
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return fmt.Errorf("Selected file is missing or inaccessible")
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("Cannot edit a symbolic link or a path through one")
		}
		if current == filepath.Join(root, name) && !info.Mode().IsRegular() {
			return fmt.Errorf("Select a regular file")
		}
	}
	return nil
}

func (a *app) discardFile() { a.restoreSelectedFile(false) }

func (a *app) restoreSelectedFile(pickRevision bool) {
	b := a.browser(a.focus)
	if b == nil {
		return
	}
	c := a.snapshot.Working()
	if a.revisionFiles[a.focus] != nil {
		c = b.revision
		if !pickRevision && !a.removeWarning(!b.tree, "Switch to changed files (V) before discarding") {
			return
		}
	}
	row, ok := b.row()
	if !a.removeWarning(ok, "Select a file or directory to discard its changes") {
		return
	}
	if !a.removeWarning(c.ID != "" && !c.Immutable, "Selected change is unavailable or immutable") {
		return
	}
	paths := row.file.Paths()
	label := row.path
	if row.directory() {
		members := make(map[string]bool, len(row.members))
		for _, name := range row.members {
			members[name] = true
		}
		paths = markedPaths(b.entries, members)
		label = row.path + "/"
		if row.path == "." {
			label = "All changes"
		}
		label = fmt.Sprintf("%s · %d changed files", label, len(row.members))
	} else if row.file.Source != "" {
		label = row.file.Source + " → " + label
	}
	if pickRevision {
		p, root := a.focus, a.runner.Root
		a.chooseTarget("Restore selected paths from revision", c.ID, func(from jj.Change) {
			if a.focus != p || a.runner.Root != root || a.revisionFiles[p] != b {
				a.warn("Selection changed; review it again")
				return
			}
			a.confirmRows("Restore selected paths?", "Restore paths", func() {
				a.mutate(jj.RestoreFiles(from.ID, c.ID, paths), all(a.sameChange(c, false), a.sameTarget(from.ID)))
			}, revisionDetail("From:", from), revisionDetail("Into:", c), item{title: label}, item{title: "Replace only these paths, including deletions. Descendant commits may be rewritten."})
		})
		a.modal.overlayHeight = min(12, a.modal.view.GetItemCount()+2)
		a.showMenu()
		return
	}
	args := jj.DiscardFiles(c.ID, paths)
	if len(args) == 0 {
		return
	}
	a.confirmRows("Discard selected changes?", "Discard changes", func() {
		check := a.sameChange(c, false)
		if b == a.workingFiles {
			check = all(check, func() error {
				current, err := a.lookup("@")
				if err != nil || current.ID != c.ID || current.Immutable {
					return stale
				}
				return nil
			})
		}
		a.mutate(args, check)
	}, revisionDetail("In:", c), item{title: label}, item{title: "Restore the parent versions of these files. Newly added files will be removed. Descendant commits may be rewritten."})
}

func (a *app) commitFiles() {
	if len(a.workingFiles.partial) != 0 {
		if len(a.workingFiles.marked) != 0 {
			a.warn("Press h to commit marked lines or Esc to clear line marks first")
			return
		}
		a.commitHunks()
		return
	}
	marks := a.workingFiles.marked
	a.commitPaths(markedPaths(a.snapshot.Files, marks), fmt.Sprintf("Marked files: %d", len(marks)), commitOptions{})
}

type pickedFile struct {
	lines  []string
	hunks  []int
	marked map[int]bool
}

func (b *fileBrowser) markedLines() int {
	n := 0
	for _, f := range b.partial {
		n += len(f.marked)
	}
	return n
}

type hunkPicker struct {
	origin  pane
	review  panel
	lines   []string
	marked  map[int]bool
	paths   map[int]string
	patches map[int]*pickedFile
	hunks   map[int]*pickHunk
}

type pickHunk struct {
	end, total, selected int
}

func (a *app) pickHunks() {
	if a.picking != nil || a.deferAction("Pick hunks", nil, a.pickHunks) {
		return
	}
	if a.focus == preview && (len(a.previewHunks) == 0 || !a.previewWorking || !a.selectedRevision().Working || a.textSelection[preview].active) {
		a.warn("Open a working-copy patch to pick hunks")
		return
	}
	wc := a.snapshot.Working()
	if !a.removeWarning(wc.ID != "" && !wc.Immutable, "Working-copy change is unavailable or immutable") {
		return
	}
	marks := a.workingFiles.marked
	if len(marks) == 0 {
		marks = make(map[string]bool)
		browser := a.workingFiles
		if a.focus == preview {
			browser = a.previewBrowser()
		}
		if browser == nil {
			for _, f := range a.snapshot.Files {
				marks[f.Path] = true
			}
		} else {
			row, ok := browser.row()
			if !ok {
				a.warn("Select a file or directory first")
				return
			}
			for _, name := range row.members {
				marks[name] = true
			}
		}
	}
	paths := markedPaths(a.snapshot.Files, marks)
	if !a.removeWarning(len(paths) > 0, "Select a file or directory first") {
		return
	}
	a.openOverlayMenu("Pick hunks", []item{
		{title: "In lj", pick: func() { a.pickInlineHunks(wc, marks) }},
		{title: "Native JJ editor", pick: func() {
			details := fmt.Sprintf("Files: %d · Select hunks in JJ after entering a description.\nCancel instead of accepting no hunks to avoid an empty commit.", len(marks))
			a.commitPaths(paths, details, commitOptions{interactive: true})
		}},
	})
}

func (a *app) pickInlineHunks(wc jj.Change, marks map[string]bool) {
	var paths []string
	headers := make(map[string]string)
	for _, f := range a.snapshot.Files {
		if !marks[f.Path] || !slices.Contains([]string{"A", "M", "D"}, f.Status) || jj.Clean(f.Path) != f.Path || strings.ContainsAny(f.Path, "\n\t") {
			continue
		}
		paths = append(paths, f.Path)
		headers["diff --git a/"+f.Path+" b/"+f.Path] = f.Path
	}
	if !a.removeWarning(len(paths) != 0, "Select changed text files without conflicts or renames") {
		return
	}
	origin, source, review := a.focus, a.source, a.reviewList
	current := a.workingFiles.list.GetCurrentItem()
	selected := markedPaths(a.snapshot.Files, a.workingFiles.marked)
	a.backgroundNamed("Loading hunks", func() func() {
		plain := a.runner.HunkDiff(wc.ID, paths, false)
		colored := a.runner.HunkDiff(wc.ID, paths, true)
		return func() {
			a.record(plain, colored)
			if a.focus != origin || a.source != source || a.reviewList != review || a.modal != nil || a.input != nil || a.snapshot.Working().ID != wc.ID ||
				a.workingFiles.list.GetCurrentItem() != current || !slices.Equal(selected, markedPaths(a.snapshot.Files, a.workingFiles.marked)) {
				return
			}
			if plain.Err != nil || colored.Err != nil || !strings.HasSuffix(plain.Stdout, "\n") || jj.Clean(colored.Stdout) != jj.Clean(plain.Stdout) {
				a.warn("No complete text patch available for hunk selection")
				return
			}
			filesAt, hunks := patchHeaders(plain.Stdout)
			if len(hunks) == 0 || len(filesAt) == 0 {
				a.warn("No text hunks to select")
				return
			}
			pick := &hunkPicker{origin: origin, review: review, lines: strings.Split(plain.Stdout, "\n"), marked: make(map[int]bool), paths: make(map[int]string), patches: make(map[int]*pickedFile)}
			for i, line := range filesAt {
				name := headers[pick.lines[line]]
				if name == "" || line+1 >= len(pick.lines) || strings.HasPrefix(pick.lines[line+1], "old mode ") {
					a.warn("Unsupported path or mode change; narrow the selection")
					return
				}
				pick.paths[line] = name
				end := len(pick.lines) - 1
				if i+1 < len(filesAt) {
					end = filesAt[i+1]
				}
				f := a.workingFiles.partial[name]
				if f == nil {
					f = &pickedFile{lines: pick.lines[line:end], marked: make(map[int]bool)}
					first, _ := slices.BinarySearch(hunks, line)
					for _, h := range hunks[first:] {
						if h >= end {
							break
						}
						f.hunks = append(f.hunks, h-line)
					}
				} else if !slices.Equal(f.lines, pick.lines[line:end]) {
					a.warn("Patch changed; clear line marks in Files with Esc")
					return
				}
				pick.patches[line] = f
				for offset := range f.marked {
					pick.marked[line+offset] = true
				}
			}
			pick.hunks = make(map[int]*pickHunk)
			for _, start := range hunks {
				h := &pickHunk{end: start + 1}
				for h.end < len(pick.lines)-1 {
					line := pick.lines[h.end]
					if line == "" || !strings.ContainsAny(line[:1], " +-\\") {
						break
					}
					if line[0] == '+' || line[0] == '-' {
						h.total++
						if pick.marked[h.end] {
							h.selected++
						}
					}
					h.end++
				}
				pick.hunks[start] = h
			}
			a.picking = pick
			a.reviewList = a.view(source)
			a.filters[preview] = ""
			a.previewFiles, a.previewHunks, a.previewWorking = filesAt, hunks, true
			a.previewText = "  " + strings.ReplaceAll(strings.TrimSuffix(ansiMarkup(colored.Stdout), "\n"), "\n", "\n  ")
			a.textSelection[preview] = textSelection{}
			a.renderText(preview)
			a.setFocus(preview)
			s, last := a.textCursor(a.previewView)
			a.jumpPreview(s, last, hunks[0])
			a.notice("")
		}
	})
}

func (a *app) leaveHunks() {
	pick := a.picking
	a.picking, a.requested, a.reviewList = nil, "", pick.review
	a.setFocus(pick.origin)
}

func (a *app) toggleHunk() {
	s, _ := a.textCursor(a.previewView)
	pick := a.picking
	lo, hi := s.cursor, s.cursor
	if s.active {
		lo, hi = min(s.anchor, s.cursor), max(s.anchor, s.cursor)
		s.active = false
	} else if h := pick.hunks[lo]; h != nil {
		lo, hi = lo+1, h.end-1
	}
	var lines []int
	mark := false
	for i := lo; i <= hi && i < len(pick.lines); i++ {
		start := a.previewHunks[headerIndex(a.previewHunks, i)]
		if i <= start || i >= pick.hunks[start].end {
			continue
		}
		if ch := pick.lines[i][0]; ch == '+' || ch == '-' {
			lines = append(lines, i)
			mark = mark || !pick.marked[i]
		}
	}
	for _, i := range lines {
		base := a.previewFiles[headerIndex(a.previewFiles, i)]
		f, name := pick.patches[base], pick.paths[base]
		h := pick.hunks[a.previewHunks[headerIndex(a.previewHunks, i)]]
		if mark && !pick.marked[i] {
			pick.marked[i] = true
			f.marked[i-base] = true
			a.workingFiles.partial[name] = f
			h.selected++
		} else if !mark {
			delete(pick.marked, i)
			delete(f.marked, i-base)
			if len(f.marked) == 0 {
				delete(a.workingFiles.partial, name)
			}
			h.selected--
		}
	}
	a.workingFiles.render()
	a.notice("")
}

func (a *app) commitHunks() {
	count := a.workingFiles.markedLines()
	if !a.removeWarning(count > 0, "Mark hunks or lines with Space first") {
		return
	}
	var paths []string
	var reverse strings.Builder
	for _, row := range a.snapshot.Files {
		f := a.workingFiles.partial[row.Path]
		if f == nil {
			continue
		}
		patch, err := jj.UnselectedPatch(row.Path, f.lines, 0, f.hunks, f.marked)
		if err != nil {
			a.warn(err.Error())
			return
		}
		paths = append(paths, row.Path)
		reverse.WriteString(patch)
	}
	a.commitPaths(paths, fmt.Sprintf("Marked lines: %d · Files: %d", count, len(paths)), commitOptions{reverse: reverse.String()})
}

type commitOptions struct {
	interactive bool
	reverse     string
}

func (a *app) commitPaths(paths []string, details string, options commitOptions) {
	if len(paths) == 0 {
		a.warn("Mark files with Space first")
		return
	}
	wc := a.snapshot.Working()
	if wc.ID == "" || wc.Immutable {
		a.warn("Working-copy change is unavailable or immutable")
		return
	}
	a.descriptionInput("Commit", details, a.commitDraft, func(message string) {
		if strings.TrimSpace(message) == "" {
			a.warn("Enter a commit description")
			return
		}
		args := jj.CommitFiles(message, paths)
		if options.interactive {
			args = slices.Insert(args, 1, "--interactive")
		} else if options.reverse != "" {
			args = slices.Insert(args, 1, "--tool", "lj-hunks", `--config=merge-tools.lj-hunks.program="git"`, `--config=merge-tools.lj-hunks.edit-args=["-C","$right","apply","--reverse","--whitespace=nowarn","-"]`)
		}
		a.executeFollowing(options, args, a.sameWorkingCopy(wc), func() {
			clear(a.workingFiles.marked)
			clear(a.workingFiles.partial)
			a.commitDraft = ""
		})
	})
	field := a.input.(*tview.TextArea)
	field.SetChangedFunc(func() { a.commitDraft = field.GetText() })
}

func (a *app) sameWorkingCopy(wc jj.Change) guard {
	return func() error {
		current, err := a.lookup("@")
		if err != nil || current.ID != wc.ID || current.Immutable {
			return stale
		}
		return nil
	}
}

func (a *app) absorbFiles() {
	b := a.workingFiles
	paths := markedPaths(a.snapshot.Files, b.marked)
	if !a.removeWarning(len(paths) > 0, "Mark files with Space first") {
		return
	}
	wc := a.snapshot.Working()
	if !a.removeWarning(wc.ID != "" && !wc.Immutable, "Working-copy change is unavailable or immutable") {
		return
	}
	a.confirmRows("Absorb marked edits?", "Absorb", func() {
		a.runMarked("Absorb", jj.AbsorbFiles(paths), a.sameWorkingCopy(wc), b.marked)
	}, revisionDetail("Source (@):", wc),
		item{title: fmt.Sprintf("%d marked path(s): move edits to the mutable commits that last changed those lines. Unmatched and unmarked edits stay in @.", len(paths))},
		item{title: "JJ rewrites descendants, which can cause conflicts, and may replace an empty, undescribed @."})
}

func (a *app) amendFiles() {
	if a.deferAction("Amend files", nil, a.amendFiles) {
		return
	}
	b := a.workingFiles
	paths := markedPaths(a.snapshot.Files, b.marked)
	if len(paths) == 0 {
		a.warn("Mark files with Space first")
		return
	}
	wc := a.snapshot.Working()
	if wc.ID == "" || wc.Immutable || len(wc.Parents) != 1 {
		a.warn("Amend requires a mutable working copy with exactly one parent")
		return
	}
	a.background(func() func() {
		result := a.runner.Changes(wc.Parents[0])
		parent, err := jj.Lookup(result)
		return func() {
			a.record(result)
			if a.bindingScope() != files || a.modal != nil || a.input != nil || a.snapshot.Working().ID != wc.ID || !slices.Equal(paths, markedPaths(a.snapshot.Files, b.marked)) {
				return
			}
			if err != nil || parent.Immutable {
				a.warn("Parent is immutable or unavailable")
				return
			}
			check := all(a.sameChange(parent, false), func() error {
				current, err := a.lookup("@")
				if err != nil || current.ID != wc.ID || current.Immutable || !slices.Equal(current.Parents, wc.Parents) {
					return stale
				}
				return nil
			})
			a.confirmRows("Amend Parent Commit?", "Amend Commit", func() {
				a.executeFollowing(commitOptions{}, jj.AmendFiles(wc.ID, parent.ID, paths), check, func() { clear(b.marked) })
			}, revisionDetail("Target (@-):", parent), item{title: fmt.Sprintf("Move %d marked paths into the parent. Keep its description. Unmarked changes stay in @; descendants are rewritten.", len(paths))})
		}
	})
}

func (a *app) revisionFileAction(action string) {
	b := a.revisionFiles[a.focus]
	c, wc := b.revision, a.snapshot.Working()
	if c.ID == "" {
		a.warn("Open a revision’s files from Changes first")
		return
	}
	if action != "restore" && (b.tree || c.Immutable) {
		a.warn("Split and move require the changed-files view of a mutable revision")
		return
	}
	if action != "split" && (wc.ID == "" || wc.Immutable || wc.ID == c.ID) {
		a.warn("Select an earlier revision and a writable working copy")
		return
	}
	paths := markedPaths(b.entries, b.marked)
	if action == "restore" && len(paths) == 0 {
		if row, ok := b.row(); ok {
			paths = row.members
		}
	}
	if len(paths) == 0 {
		a.warn("Mark files with Space first")
		return
	}
	check := a.sameChange(c, false)
	var args []string
	var title, detail string
	switch action {
	case "split":
		if len(b.marked) == len(b.entries) {
			a.warn("Leave at least one changed file unmarked to split")
			return
		}
		args = jj.SplitFiles(c.ID, paths)
		title, detail = "Split marked files", "Marked changes go into the first commit; the rest go into its child"
	case "move":
		args = jj.MoveFiles(c.ID, wc.ID, paths)
		title, detail = "Move marked changes to @", "Rewrites the source and applies the marked changes to @; conflicts are possible"
	case "restore":
		args = jj.RestoreFiles(c.ID, wc.ID, paths)
		title, detail = "Checkout marked files to @", "Replaces marked paths in @ with their state in this revision, including deletions"
	}
	if action != "split" {
		check = all(check, func() error {
			current, err := a.lookup("@")
			if err != nil || current.ID != wc.ID || current.Immutable {
				return stale
			}
			return nil
		})
	}
	a.confirmRows(title+"?", title, func() {
		a.execute(action == "split", true, check, nil, nil, "", args)
	}, revisionDetail("From:", c), item{title: fmt.Sprintf("%d selected files. %s", len(paths), detail)})
}

func (a *app) switchFilesTab() {
	if a.workspaceList == nil {
		a.workspaceList = listView(false)
	}
	a.workspacesActive = !a.workspacesActive
	a.renderWorkspaces()
	a.setFocus(files)
}

func (a *app) workspace() jj.Workspace {
	if a.workspaceList != nil {
		i := a.workspaceList.GetCurrentItem()
		if i >= 0 && i < len(a.workspacesShown) {
			return a.workspacesShown[i]
		}
	}
	return jj.Workspace{}
}

func (a *app) renderWorkspaces() {
	if a.workspaceList == nil {
		return
	}
	a.workspaceList.SetChangedFunc(nil)
	selected := a.workspace().Name
	a.workspacesShown = nil
	a.workspaceList.Clear()
	index := 0
	for _, w := range a.snapshot.Workspaces {
		if !literal(w.Name+" "+w.Root+" "+w.Description, a.workspaceQuery) {
			continue
		}
		label := tview.Escape(jj.Clean(w.Name))
		if w.Current {
			label = "[green]●[-] " + label
		} else {
			label = "  " + label
		}
		if w.Current && a.snapshot.Stale {
			label += " [yellow](stale)[-]"
		}
		label += " [gray]" + tview.Escape(jj.Clean(w.Root)) + "[-]"
		if w.Name == selected {
			index = len(a.workspacesShown)
		}
		a.workspacesShown = append(a.workspacesShown, w)
		a.workspaceList.AddItem(label, "", 0, nil)
	}
	if len(a.workspacesShown) == 0 {
		a.workspaceList.AddItem("No matching workspaces", "", 0, nil)
	}
	a.workspaceList.SetCurrentItem(index)
	a.workspaceList.SetChangedFunc(a.workspaceChanged)
}

func (a *app) workspaceChanged(index int, _ string, _ string, _ rune) {
	a.workspaceList.SetChangedFunc(nil)
	a.workspaceList.SetCurrentItem(index)
	a.workspaceList.SetChangedFunc(a.workspaceChanged)
	if a.workspacesActive && a.source == files {
		a.requestPreview()
	}
}

func (a *app) createWorkspace() {
	a.openInput("Create Workspace", "Destination Directory", "", func(destination string) {
		if strings.TrimSpace(destination) == "" {
			a.warn("Enter a destination directory")
			return
		}
		if !filepath.IsAbs(destination) {
			destination = filepath.Join(a.runner.Root, destination)
		}
		a.mutate([]string{"workspace", "add", "--", destination}, nil)
	}, "Relative paths start at the active workspace root. Use ../name to create a sibling workspace.")
}

func (a *app) forgetWorkspace() { a.removeWorkspace(false) }

func (a *app) removeWorkspace(deleteFiles bool) {
	w := a.workspace()
	if w.Name == "" {
		a.warn("Select a workspace first")
		return
	}
	if w.Current {
		a.warn("Switch to another workspace before forgetting or deleting this one")
		return
	}
	command, title := "forget", "Forget workspace?"
	details := "Stop tracking " + jj.Clean(w.Name) + ". Its directory and files will remain on disk."
	if deleteFiles {
		if w.Root == "" {
			a.warn("Workspace path is not recorded by JJ; cannot delete safely")
			return
		}
		command, title = "remove", "Delete workspace and files?"
		details = "Remove " + jj.Clean(w.Name) + " and delete its directory and contents: " + jj.Clean(w.Root) + ". JJ snapshots its working-copy state first. The main workspace cannot be removed."
	}
	a.confirm(title, details, func() {
		a.mutate([]string{"workspace", command, "--", w.Name}, func() error {
			rows, err := jj.DecodeWorkspaces(a.runner.Workspaces())
			if err != nil {
				return err
			}
			for _, row := range rows {
				if row.Name == w.Name && row.Root == w.Root && row.ID == w.ID && !row.Current {
					return nil
				}
			}
			return stale
		})
	})
}

func (a *app) updateStaleWorkspace() {
	if a.deferAction("Update stale workspace", nil, a.updateStaleWorkspace) {
		return
	}
	runner := a.runner
	name := "current workspace"
	if a.bindingScope() == workspaceBrowser {
		w := a.workspace()
		if w.Name == "" || w.Root == "" {
			a.warn("Select a workspace with a recorded path")
			return
		}
		runner.Root, name = w.Root, w.Name
	}
	a.confirmRows("Update Stale Workspace", "Update", func() {
		if a.busy || a.working {
			a.blockedMessage = "Not queued: workspace update; retry after current operation"
			a.titles()
			return
		}
		a.busy = true
		a.titles()
		a.background(func() func() {
			rows, err := jj.DecodeWorkspaces(runner.Workspaces())
			valid := false
			for _, w := range rows {
				if w.Current && w.Root == runner.Root {
					for _, source := range rows {
						valid = valid || source.Root == a.runner.Root
					}
				}
			}
			result := jj.Result{Err: stale, Label: "Validate workspace"}
			if err != nil {
				result.Err = err
			} else if valid {
				result = runner.JJ(false, false, "workspace", "update-stale")
			}
			return func() {
				a.busy = false
				a.record(result)
				if result.Err != nil {
					a.statusNotice("Could not update stale workspace; see command log", "red")
					return
				}
				a.refresh("Updated workspace: "+jj.Clean(name)+"; inspect status for conflicts", "green")
			}
		})
	}, item{title: "Workspace: " + jj.Clean(name)}, item{title: "Path: " + jj.Clean(runner.Root)},
		item{title: "Run jj workspace update-stale in this directory. JJ reconciles working-copy files and may report conflicts. Other workspaces are not updated."})
}

func (a *app) switchWorkspace() {
	if a.deferAction("Switch workspace", nil, a.switchWorkspace) {
		return
	}
	w := a.workspace()
	if w.Name == "" || w.Current {
		a.notice("Select another workspace")
		return
	}
	if w.Root == "" {
		a.warn("Workspace path is not recorded by JJ")
		return
	}
	a.openOverlayMenu("Switch Workspace", []item{
		{title: "Cancel", pick: func() {}},
		{title: "Open in lj", detail: "Operate in this workspace; keep the shell directory unchanged.", pick: func() { a.openWorkspace(w, false) }},
		{title: "Switch to Workspace Directory", detail: "Exit lj and change the shell directory; requires shell integration.", pick: func() {
			if a.leaveWorkspace == nil {
				a.output("Enable Shell Integration", "Add this line to ~/.bashrc or ~/.zshrc, then reload your shell:\n\neval \"$(lj --shell-integration)\"\n\nLaunch lj through the shell function to enable directory switching.")
				return
			}
			a.openWorkspace(w, true)
		}},
		{title: "Workspace: " + jj.Clean(w.Name)},
		{title: "Path: " + jj.Clean(w.Root)},
	})
}

func (a *app) openWorkspace(w jj.Workspace, leave bool) {
	if a.deferAction("Open workspace", nil, func() { a.openWorkspace(w, leave) }) {
		return
	}
	a.busy = true
	a.titles()
	runner := a.runner
	a.background(func() func() {
		result := runner.JJ(true, false, "status")
		results := []jj.Result{result}
		err := result.Err
		var snapshot jj.Snapshot
		if err == nil {
			runner.Root = w.Root
			result = runner.Workspaces()
			results = append(results, result)
			var rows []jj.Workspace
			rows, err = jj.DecodeWorkspaces(result)
			if err == nil {
				valid, sameRepo := false, false
				for _, row := range rows {
					if row.Root == a.runner.Root && !row.Current {
						sameRepo = true
					}
					if row.Name == w.Name && row.Root == w.Root && row.Current {
						valid = true
					}
				}
				if !valid || !sameRepo {
					err = stale
				}
			}
			if err == nil && !leave {
				var reads []jj.Result
				snapshot, reads, err = runner.Snapshot()
				results = append(results, reads...)
			}
		}
		return func() {
			a.busy = false
			a.record(results...)
			if err != nil {
				if slices.ContainsFunc(results, func(r jj.Result) bool { return r.StaleWorkspace() }) {
					a.statusNotice("Workspace is stale; select it in Workspaces and press Shift+U", "yellow")
				} else {
					a.statusNotice("Could not switch workspace; refresh or see command log", "red")
				}
				return
			}
			if leave {
				a.leaveWorkspace(w.Root)
				a.quit()
				return
			}
			runner.Control = a.runner.Control
			a.runner, a.snapshot = runner, snapshot
			a.distanceGeneration++
			clear(a.bookmarkDistances[:])
			clear(a.distanceRequested[:])
			a.upstreamDistances = nil
			clear(a.revisionFiles[:])
			a.closeBookmarkHistory()
			a.commitFilter = nil
			clear(a.markedChanges)
			a.changeRangeAdded = nil
			a.operationLog.key, a.evolutionLog.key = "", ""
			a.workingFiles = a.newFileBrowser(files, "No working-copy changes")
			a.views[files] = a.workingFiles.list
			a.workingFiles.entries = snapshot.Files
			a.workingFiles.render()
			a.statusText = workingSummary(snapshot)
			a.renderText(status)
			a.renderRefs()
			a.renderChanges()
			a.renderWorkspaces()
			a.requested = ""
			a.setFocus(files)
			a.statusNotice("Switched to "+jj.Clean(w.Name), "green")
			a.loadBookmarkDistances()
		}
	})
}
