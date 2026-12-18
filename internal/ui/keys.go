package ui

import (
	"context"
	"errors"
	"fmt"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"lj/internal/config"
	"lj/internal/jj"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"
)

type binding struct {
	key, label string
	scope      pane
	run        func()
}

func (a *app) cyclePane(step pane) {
	if a.reviewList == nil {
		a.setFocus((a.focus + global + step) % global)
	} else if a.focus == preview {
		a.setFocus(a.source)
	} else {
		a.setFocus(preview)
	}
}

func (a *app) defaultBindings() []binding {
	bindings := []binding{
		{"1", "Focus status", global, func() { a.setFocus(status) }},
		{"2", "Focus files or workspaces", global, func() { a.setFocus(files) }},
		{"3", "Focus bookmarks", global, func() { a.setFocus(bookmarks) }},
		{"4", "Focus changes", global, func() { a.setFocus(changes) }},
		{"@", "Jump to the working-copy change", global, a.jumpToWorkingCopy},
		{"5", "Focus command log", global, func() { a.renderHistory(); a.setFocus(history) }},
		{"0", "Focus preview", global, func() { a.setFocus(preview) }},
		{"Enter", "Open working-copy files", status, a.openWorkingFiles},
		{"Tab", "Cycle panes or switch review sides", global, func() { a.cyclePane(1) }},
		{"Shift+Tab", "Cycle panes backward or switch review sides", global, func() { a.cyclePane(-1) }},
		{"z", "Zoom or unzoom the focused pane", global, func() { a.zoomed = !a.zoomed; a.layout(); a.titles() }},
		{"Space", "Toggle file selection", files, a.toggleFile},
		{"H", "Show history of the highlighted file", files, a.openFileHistory},
		{"H", "Show history of the highlighted file", revisionBrowser, a.openFileHistory},
		{"c", "Commit marked lines or whole files", files, a.commitFiles},
		{"h", "Commit hunks from marked files or the highlighted path", files, a.pickHunks},
		{"h", "Pick hunks to commit from the working-copy patch", preview, a.pickHunks},
		{"a", "Amend parent commit with marked files", files, a.amendFiles},
		{"A", "Absorb marked edits into mutable ancestors", files, a.absorbFiles},
		{"d", "Discard changes to the selected file or directory", files, a.discardFile},
		{"d", "Discard selected file or directory changes from this revision", revisionBrowser, a.discardFile},
		{"g", "Restore selected paths from a picked revision into this revision", revisionBrowser, func() { a.restoreSelectedFile(true) }},
		{"s", "Split marked files from the viewed change", revisionBrowser, func() { a.revisionFileAction("split") }},
		{"m", "Move marked changes into @", revisionBrowser, func() { a.revisionFileAction("move") }},
		{"r", "Checkout marked file versions into @", revisionBrowser, func() { a.revisionFileAction("restore") }},
		{"V", "Toggle full tree or changed files", revisionBrowser, func() { b := a.revisionFiles[a.focus]; a.loadRevisionFiles(b.revision, !b.tree) }},
		{"Enter", "Toggle directory or focus file diff", files, a.openFileRow},
		{"Space", "Toggle file selection", revisionBrowser, a.toggleFile},
		{"Enter", "Toggle directory or focus file preview", revisionBrowser, a.openFileRow},
		{"Esc", "Return to the revision list", revisionBrowser, a.resetRevisionFiles},
		{"Ctrl+O", "Copy full commit ID", global, func() { a.copyRevisionID(false) }},
		{"Ctrl+Meta+O", "Copy full change ID", global, func() { a.copyRevisionID(true) }},
		{"y", "Copy current line", global, a.copyCurrentLine},
		{"?", "Help and keybindings", global, a.help},
		{"x", "Custom Commands", global, a.customMenu},
		{"/", "Search within the current view", global, a.search},
		{"Ctrl+R", "Refresh workspace", global, func() { a.refresh("Refreshed", "green") }},
		{"U", "Update stale workspace (selected in Workspaces; otherwise current)", global, a.updateStaleWorkspace},
		{"q", "Quit", global, a.quit},
		{"Ctrl+C", "Quit", global, a.quit},
		{"[", "Previous bookmark tab", bookmarks, func() { a.switchTab(-1) }},
		{"]", "Next bookmark tab", bookmarks, func() { a.switchTab(1) }},
		{"m", "All remotes: filter or manage (n Add, e Edit, d Delete)", bookmarks, a.filterRemote},
		{"n", "Create local bookmark or tag", bookmarks, a.createRef},
		{"r", "Rename local bookmark", bookmarks, a.rename},
		{"d", "Delete tag or delete/forget bookmark", bookmarks, a.removeRef},
		{"u", "Track or untrack remote bookmark", bookmarks, a.track},
		{"P", "Push selected bookmark or tag", bookmarks, a.push},
		{"f", "Fetch a remote", bookmarks, a.fetch},
		{"Space", "Resume bookmark work or start a new working copy on a bookmark or tag", bookmarks, a.checkoutBookmark},
		{"t", "Tug local bookmark to @-", bookmarks, a.tug},
		{"R", "Rebase selected bookmark branch", bookmarks, a.rebase},
		{"Left", "Fold branch to its junction (including bookmarks and marks)", changes, func() {
			if a.foldedAt == "" {
				a.toggleHistoryFold()
			}
		}},
		{"Right", "Expand folded ancestors", changes, func() {
			if a.foldedAt != "" {
				a.toggleHistoryFold()
			}
		}},
		{"D", "Toggle revision details", changes, func() { a.compactChanges = !a.compactChanges; a.renderChanges(); a.titles() }},
		{"-", "Minimize or restore the focused panel", global, func() { a.minimized[a.focus] = !a.minimized[a.focus]; a.layout(); a.titles() }},
		{"s", "Split working copy interactively", changes, a.split},
		{"S", "Squash marked changes or the current change into parent", changes, a.squash},
		{"d", "Abandon selected change", changes, a.abandon},
		{"r", "Reword selected change", changes, a.reword},
		{"Ctrl+J", "Move selected change down one row (before its parent)", changes, func() { a.reorder(1) }},
		{"Ctrl+K", "Move selected change up one row (after its child)", changes, func() { a.reorder(-1) }},
		{"R", "Rebase working-copy branch (@)", changes, a.rebaseWorkingCopy},
		{"d", "Toggle diff", preview, func() {
			if a.reviewList != nil {
				a.showChangeSummary()
				return
			}
			a.diff = !a.diff
			a.requestPreview()
		}},
		{"i", "Toggle internal commands", history, func() { a.showReads = !a.showReads; a.renderHistory() }},
		{"Enter", "Open reference history or working-copy files", bookmarks, a.openBookmarkHistory},
		{"Enter", "Open selected change’s files", bookmarkHistory, a.openRevisionFiles},
		{"Esc", "Clear filter or marks, or return to bookmarks and tags", bookmarkHistory, func() { a.closeBookmarkHistory(); a.changeRangeAdded = nil; a.setFocus(bookmarks) }},
		{"Enter", "Open selected change’s files", changes, a.openRevisionFiles},
		{"n", "Next file or next search match", preview, func() { a.stepPreview(1) }},
		{"p", "Previous file or previous search match", preview, func() { a.stepPreview(-1) }},
		{"N", "Previous text match", preview, func() { a.stepText(-1) }},
		{"n", "Next text match", status, func() { a.stepText(1) }},
		{"N", "Previous text match", status, func() { a.stepText(-1) }},
	}
	for _, scope := range []pane{changes, history, nativeHistory, operationHistory} {
		bindings = append(bindings,
			binding{"[", "Previous history tab", scope, a.switchHistoryTab},
			binding{"]", "Next history tab", scope, a.switchHistoryTab})
	}
	for _, scope := range []pane{files, revisionBrowser} {
		bindings = append(bindings,
			binding{"E", "Edit selected file with ui.editor", scope, func() { a.editFile(false) }},
			binding{"M", "Resolve selected conflict with ui.merge-editor", scope, func() { a.editFile(true) }})
	}
	for _, scope := range []pane{files, workspaceBrowser} {
		bindings = append(bindings,
			binding{"[", "Previous files tab", scope, a.switchFilesTab},
			binding{"]", "Next files tab", scope, a.switchFilesTab})
	}
	bindings = append(bindings,
		binding{"Space", "Switch workspace", workspaceBrowser, a.switchWorkspace},
		binding{"n", "Create workspace", workspaceBrowser, a.createWorkspace},
		binding{"d", "Forget workspace (keep files)", workspaceBrowser, a.forgetWorkspace},
		binding{"D", "Delete workspace and files", workspaceBrowser, func() { a.removeWorkspace(true) }},
		binding{"u", "Undo latest repository operation", operationHistory, func() { a.operationAction(false) }},
		binding{"r", "Restore selected repository operation", operationHistory, func() { a.operationAction(true) }},
		binding{"n", "Next text match", nativeHistory, func() { a.stepText(1) }},
		binding{"N", "Previous text match", nativeHistory, func() { a.stepText(-1) }})
	bindings = append(bindings, binding{"v", "Toggle line selection; move to extend, y copies, Esc clears", history, func() { a.handleCopyListKey("v") }})
	for _, scope := range []pane{preview, status, nativeHistory, history} {
		if scope != history {
			bindings = append(bindings, binding{"v", "Toggle line selection; move to extend, y copies, Esc clears", scope, func() { a.handleTextNavigation("v") }})
		}
		for _, delta := range []int{-1, 1} {
			key := "Shift+↓"
			if delta < 0 {
				key = "Shift+↑"
			}
			bindings = append(bindings, binding{key, "Extend text line selection; y copies, Esc clears", scope, func() {
				if !a.handleCopyListKey(key) {
					if view, ok := a.view(a.focus).(*tview.TextView); ok {
						a.selectTextLines(view, delta)
					}
				}
			}})
		}
	}
	for _, key := range []string{",", ".", "<", ">"} {
		description := map[string]string{",": "Previous list page", ".": "Next list page", "<": "Scroll list to top", ">": "Scroll list to bottom"}[key]
		bindings = append(bindings, binding{key, description, global, func() { a.handleListNavigation(key) }})
	}
	for _, scope := range []pane{files, revisionBrowser, changes, bookmarkHistory} {
		bindings = append(bindings,
			binding{"v", "Toggle range selection; move to extend, Esc stops", scope, func() { a.handleListNavigation("v") }},
			binding{"p", "Review full patch in split Preview", scope, a.reviewPatch})
	}
	for _, scope := range []pane{changes, bookmarkHistory} {
		bindings = append(bindings, binding{"L", "Load another history batch", scope, a.loadMoreHistory})
	}
	for _, scope := range []pane{files, bookmarks, changes, bookmarkHistory} {
		bindings = append(bindings, binding{"Ctrl+S", "Filter by path, author, commit metadata, or changed lines", scope, a.openCommitFilter})
	}
	for _, scope := range []pane{bookmarks, changes, bookmarkHistory} {
		bindings = append(bindings, binding{"V", "Show change summary in Preview", scope, a.showChangeSummary},
			binding{"g", "Reset working copy onto selected revision", scope, a.resetWorkingCopy})
	}
	for _, scope := range []pane{changes, bookmarkHistory} {
		bindings = append(bindings,
			binding{"n", "Start a new working copy on the selected change", scope, func() { a.changeWorkingCopy(false) }},
			binding{"e", "Edit the selected change as the working copy", scope, func() { a.changeWorkingCopy(true) }},
			binding{"C", "Cherry-pick the selected change or marked stack", scope, a.cherryPick},
			binding{"T", "Create tag on the selected revision", scope, func() { a.createTag(a.changeInPane(a.focus)) }},
			binding{"Space", "Toggle mark on the current change", scope, a.toggleChangeMark},
			binding{"Shift+↑", "Mark a range upward", scope, func() { a.markChangeRange(-1) }},
			binding{"Shift+↓", "Mark a range downward", scope, func() { a.markChangeRange(1) }},
			binding{"K", "Mark a range upward (also Shift+↑)", scope, func() { a.markChangeRange(-1) }},
			binding{"J", "Mark a range downward (also Shift+↓)", scope, func() { a.markChangeRange(1) }},
		)
	}
	return bindings
}
func ctrlKeyName(r rune) string {
	switch r {
	case 'c':
		return "Ctrl+C"
	case 'o':
		return "Ctrl+O"
	case 'r':
		return "Ctrl+R"
	case 's':
		return "Ctrl+S"
	case 'j':
		return "Ctrl+J"
	case 'k':
		return "Ctrl+K"
	}
	return "<c-" + string(r) + ">"
}

func keyName(e *tcell.EventKey) string {
	mods := e.Modifiers()
	if (e.Key() == tcell.KeyCtrlO || e.Key() == tcell.KeyRune && (e.Rune() == 'o' || e.Rune() == 'O') && mods&tcell.ModCtrl != 0) &&
		mods&(tcell.ModAlt|tcell.ModMeta) != 0 && mods&^(tcell.ModCtrl|tcell.ModAlt|tcell.ModMeta) == 0 {
		return "Ctrl+Meta+O"
	}
	if e.Modifiers() == tcell.ModShift {
		switch e.Key() {
		case tcell.KeyTab:
			return "Shift+Tab"
		case tcell.KeyUp:
			return "Shift+↑"
		case tcell.KeyDown:
			return "Shift+↓"
		}
	}
	switch e.Key() {
	case tcell.KeyRune:
		r := e.Rune()
		if e.Modifiers() == tcell.ModCtrl && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return ctrlKeyName(r)
		}
		if e.Modifiers()&^tcell.ModShift != 0 {
			return ""
		}
		if r == ' ' {
			return "Space"
		}
		return string(e.Rune())
	case tcell.KeyUp:
		return "↑"
	case tcell.KeyDown:
		return "↓"
	case tcell.KeyPgUp:
		return "PgUp"
	case tcell.KeyPgDn:
		return "PgDn"
	case tcell.KeyHome:
		return "Home"
	case tcell.KeyEnd:
		return "End"
	case tcell.KeyLeft:
		return "Left"
	case tcell.KeyRight:
		return "Right"
	case tcell.KeyEnter:
		return "Enter"
	case tcell.KeyTAB:
		return "Tab"
	case tcell.KeyBacktab:
		return "Shift+Tab"
	case tcell.KeyEsc:
		return "Esc"
	}
	if k := e.Key(); k >= tcell.KeyCtrlA && k <= tcell.KeyCtrlZ && e.Modifiers()&^tcell.ModCtrl == 0 {
		return ctrlKeyName('a' + rune(k-tcell.KeyCtrlA))
	}
	return ""
}
func (a *app) bindingScope() pane {
	if a.focus == files && a.workspacesActive {
		return workspaceBrowser
	}
	if a.nativeLog(a.focus) != nil {
		if a.focus == changes {
			return operationHistory
		}
		return nativeHistory
	}
	if a.revisionFiles[a.focus] != nil {
		return revisionBrowser
	}
	if a.focus == bookmarks && a.refHistory != nil {
		return bookmarkHistory
	}
	return a.focus
}

func (a *app) keys(e *tcell.EventKey) *tcell.EventKey {
	key := keyName(e)
	if a.input != nil {
		return e
	}
	if key != "" && key != "Esc" {
		a.blockedMessage = ""
	}
	if key == "Esc" && a.afterRead != nil {
		a.afterRead, a.pendingValid = nil, nil
		a.pendingLabel = ""
		a.blockedMessage = "Queued action cancelled"
		a.titles()
		return nil
	}
	if a.picking != nil && a.modal == nil && (key == "Space" || !a.textSelection[preview].active) {
		switch key {
		case "Space":
			a.toggleHunk()
			return nil
		case "c":
			a.commitHunks()
			return nil
		case "h", "d", "Tab", "Shift+Tab":
			return nil
		case "Esc":
			if a.filter(preview) == "" {
				a.leaveHunks()
				return nil
			}
		}
	}
	if a.handleCopyListKey(key) {
		return nil
	}
	if a.handleListNavigation(key) {
		return nil
	}
	if a.handleTextNavigation(key) {
		return nil
	}
	if key == "j" || key == "k" {
		arrow := tcell.KeyDown
		if key == "k" {
			arrow = tcell.KeyUp
		}
		return tcell.NewEventKey(arrow, 0, 0)
	}
	if key == "Ctrl+C" {
		if a.busy || a.working {
			a.cancelAction()
			return nil
		}
		a.quit()
		return nil
	}
	if a.modal != nil {
		if a.modal.manageRemotes && (key == "n" || key == "e" || key == "d") {
			a.manageRemote(key)
			return nil
		}
		if key == "L" && a.modal.targetPick != nil {
			a.loadMoreHistory()
			return nil
		}
		if key == "y" || key == "Ctrl+O" || key == "Ctrl+Meta+O" {
			switch key {
			case "y":
				a.copyCurrentLine()
			case "Ctrl+O":
				a.copyRevisionID(false)
			default:
				a.copyRevisionID(true)
			}
			return nil
		}
		switch key {
		case "Esc":
			if a.modal.query != "" {
				a.modal.query = ""
				if a.modal.help {
					a.fillHelp()
				} else {
					a.renderMenu()

				}
			} else {
				a.closeMenu()
			}
			return nil
		case "/", "Ctrl+S":
			a.search()
			return nil
		case "?":
			if !a.modal.help {
				a.help()
			}
			return nil
		case "@":
			if a.modal.help {
				a.searchHelp("@")
				return nil
			}
		case "a":
			if a.modal.help {
				a.modal.helpAll = !a.modal.helpAll
				a.fillHelp()
				return nil
			}
		}
		return e
	}
	scope := a.bindingScope()
	if key == "Enter" && (scope == changes || scope == bookmarkHistory) && a.canLoadMoreHistory(a.focus) {
		list := a.view(a.focus).(*styledList)
		label, _ := list.GetItemText(list.GetCurrentItem())
		if label == loadMoreHistoryLabel {
			a.loadMoreHistory()
			return nil
		}
	}
	if view, ok := a.view(a.focus).(*tview.TextView); ok {
		if key == "Shift+↑" || key == "Shift+↓" {
			delta := 1
			if key == "Shift+↑" {
				delta = -1
			}
			a.selectTextLines(view, delta)
			return nil
		}
		if key == "Esc" && a.textSelection[a.focus].active {
			a.textSelection[a.focus].active = false
			a.titles()
			return nil
		}
	}
	if key == "Esc" && a.reviewList != nil && (a.focus != preview || a.filter(preview) == "") {
		a.reviewList = nil
		a.setFocus(a.source)
		return nil
	}
	if key == "Esc" && a.focus == preview {
		if owner, filtered := a.historySplit(); filtered && a.filter(preview) == "" {
			a.setCommitFilter(owner, nil)
			return nil
		}
	}
	if key == "Esc" && (scope == changes || scope == bookmarkHistory) && a.filter(a.focus) == "" && a.historyFilter(a.focus) != nil {
		a.setCommitFilter(a.focus, nil)
		return nil
	}
	if key == "Esc" && a.filter(a.focus) != "" {
		a.setFilter(a.focus, "")
		return nil
	}
	if key == "Esc" && scope == bookmarkHistory {
		if len(a.refHistory.marked) > 0 {
			clear(a.refHistory.marked)
			a.renderBookmarkHistory()
			a.titles()
			return nil
		}
	}
	if key == "Esc" && scope != revisionBrowser && scope != bookmarkHistory {
		if scope == files && a.workingFiles != nil && len(a.workingFiles.partial) > 0 {
			clear(a.workingFiles.partial)
			a.workingFiles.render()
			a.titles()
		} else if scope == changes && len(a.markedChanges) > 0 {
			clear(a.markedChanges)
			a.renderChanges()
			a.titles()
		} else if a.focus == preview || a.focus == history {
			a.setFocus(a.source)
		}
		return nil
	}
	for _, b := range a.bindings {
		if b.key == key && (b.scope == global || b.scope == scope) {
			b.run()
			return nil
		}
	}
	return e
}
func (a *app) copyText(text, label string) {
	if text == "" {
		a.warn("No " + label + " to copy")
		return
	}
	if a.clipboard == nil {
		a.warn("Clipboard is unavailable")
		return
	}
	if err := a.clipboard(text); err != nil {
		if errors.Is(err, errClipboardRequest) {
			a.notice("Clipboard request sent for " + label + "; terminal permission required")
			return
		}
		a.warn("Clipboard copy failed: " + err.Error())
		return
	}
	a.notice("Copied " + label)
}

func clipboardCommand(platform string, getenv func(string) string, lookPath func(string) (string, error)) ([]string, error) {
	var candidates [][]string
	if platform == "darwin" && getenv("SSH_CONNECTION") == "" && getenv("SSH_TTY") == "" {
		if path, err := lookPath("/usr/bin/pbcopy"); err == nil {
			return []string{path}, nil
		}
	}
	if getenv("TMUX") != "" {
		if path, err := lookPath("tmux"); err == nil {
			return []string{path, "load-buffer", "-w", "-"}, nil
		}
	}
	if getenv("SSH_CONNECTION") != "" || getenv("SSH_TTY") != "" {
		return nil, fmt.Errorf("remote session requires terminal clipboard support")
	}
	switch platform {
	case "darwin":
		candidates = [][]string{{"/usr/bin/pbcopy"}}
	case "linux":
		if getenv("WAYLAND_DISPLAY") != "" {
			candidates = append(candidates, []string{"wl-copy"})
		}
		if getenv("DISPLAY") != "" {
			candidates = append(candidates, []string{"xclip", "-selection", "clipboard"}, []string{"xsel", "--clipboard", "--input"})
		}
	default:
		return nil, fmt.Errorf("system clipboard is unsupported on %s", platform)
	}
	for _, args := range candidates {
		if path, err := lookPath(args[0]); err == nil {
			args[0] = path
			return args, nil
		}
	}
	return nil, fmt.Errorf("no system clipboard tool available; on Linux, use wl-copy with Wayland or xclip/xsel with X11")
}

var errClipboardRequest = errors.New("terminal clipboard request sent")

func writeClipboard(screen tcell.Screen, text string) error {
	args, err := clipboardCommand(runtime.GOOS, os.Getenv, exec.LookPath)
	if err != nil {
		if screen != nil {
			screen.SetClipboard([]byte(text))
			return errClipboardRequest
		}
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdin = strings.NewReader(text)
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("%s timed out", args[0])
		}
		return fmt.Errorf("%s: %w", args[0], err)
	}
	if len(args) > 1 && args[1] == "load-buffer" {
		return errClipboardRequest
	}
	return nil
}

func (a *app) copyRevisionID(change bool) {
	revision := a.selectedRevision()
	id, label := revision.ID, "commit ID"
	if change {
		id, label = revision.Change, "change ID"
	}
	a.copyText(id, label)
}

func (list *styledList) copyText() string {
	var lines []string
	for i := 0; i < list.GetItemCount(); i++ {
		label, _ := list.GetItemText(i)
		lines = append(lines, label)
	}
	return strings.Join(lines, "\n")
}

func (a *app) handleCopyListKey(key string) bool {
	var list *styledList
	if a.modal != nil {
		if a.modal.copyLines {
			list = a.modal.view
		}
	} else if a.focus == history && !a.evolutionLog.active {
		list = a.journal
	}
	if list == nil {
		return false
	}
	if list.copySelection && list.copyContents != list.copyText() {
		list.copySelection = false
	}
	if (key == "Esc" || key == "v") && list.copySelection {
		list.copySelection = false
		return true
	}
	shift := key == "Shift+↑" || key == "Shift+↓"
	if key != "v" && !shift && !list.copySelection {
		return false
	}
	row := list.GetCurrentItem()
	_, _, _, height := list.GetInnerRect()
	page := max(1, height)
	switch key {
	case "v":
	case "Shift+↑", "↑", "k", "K":
		row--
	case "Shift+↓", "↓", "j", "J":
		row++
	case "PgUp", ",":
		row -= page
	case "PgDn", ".":
		row += page
	case "Home", "<":
		row = 0
	case "End", ">":
		row = list.GetItemCount() - 1
	default:
		return false
	}
	if list.GetItemCount() == 0 {
		return true
	}
	if !list.copySelection {
		list.copySelection = true
		list.copyAnchor = list.GetCurrentItem()
		list.copyContents = list.copyText()
	}
	list.copyCursor = min(max(0, row), list.GetItemCount()-1)
	list.SetCurrentItem(list.copyCursor)
	return true
}

func (a *app) copyCurrentLine() {
	var view panel
	if a.modal != nil {
		view = a.modal.view
	} else {
		view = a.view(a.focus)
	}
	var line string
	switch view := view.(type) {
	case *styledList:
		if view.copySelection && view.copyContents == view.copyText() {
			var lines []string
			for i := min(view.copyAnchor, view.copyCursor); i <= max(view.copyAnchor, view.copyCursor); i++ {
				label, _ := view.GetItemText(i)
				lines = append(lines, label)
			}
			text := tview.NewTextView().SetDynamicColors(true).SetText(strings.Join(lines, "\n")).GetText(true)
			a.copyText(text, "selected lines")
			return
		}
		if view.GetItemCount() > 0 {
			line, _ = view.GetItemText(view.GetCurrentItem())
			line = tview.NewTextView().SetDynamicColors(true).SetText(line).GetText(true)
		}
	case *tview.TextView:
		selection, _ := a.textCursor(view)
		if a.modal == nil && selection.active {
			lines := strings.Split(selection.text, "\n")
			lo, hi := min(selection.anchor, selection.cursor), max(selection.anchor, selection.cursor)
			a.copyText(strings.Join(lines[lo:hi+1], "\n"), fmt.Sprintf("%d selected lines", hi-lo+1))
			return
		}
		lines := strings.Split(view.GetText(true), "\n")
		if selection.cursor >= 0 && selection.cursor < len(lines) {
			line = lines[selection.cursor]
		}
	}
	a.copyText(line, "line")
}

func (a *app) help() {
	a.modal = &menu{title: "Help", view: listView(false), help: true, helpAll: true, prev: a.modal}
	a.showMenu()
	a.fillHelp()
}

func (a *app) fillHelp() {
	m := a.modal
	scope := a.bindingScope()
	toggle := "Show all panes/tabs (currently current pane only)"
	if m.helpAll {
		toggle = "Show current pane only (currently all panes/tabs)"
	}
	m.rows = nil
	action := func(key string, applicable bool, run func()) func() {
		if !applicable || m.prev != nil || key == "?" || key == "j" || key == "k" {
			return nil
		}
		return run
	}
	section := func(title string, rows []item) {
		var matching []item
		for _, row := range rows {
			if helpMatch(row, m.query) {
				matching = append(matching, row)
			}
		}
		if len(matching) > 0 {
			if len(m.rows) > 0 {
				m.rows = append(m.rows, item{heading: true})
			}
			m.rows = append(m.rows, item{title: title, heading: true})
			m.rows = append(m.rows, matching...)
		}
	}
	globalRows := []item{{title: "j/k/↑/↓  Navigate"}, {title: "@  Search by key"}, {title: "a  " + toggle}, {title: "Esc  Clear filter or close help"}}
	for _, b := range a.bindings {
		if b.scope == global && !strings.HasPrefix(b.label, "Custom: ") {
			globalRows = append(globalRows, item{title: b.key + "  " + b.label, pick: action(b.key, true, b.run)})
		}
	}
	section("Global", globalRows)
	var customRows []item
	for _, c := range a.commands {
		if c.Scope != "global" && !m.helpAll && m.query == "" && !slices.Contains(commandScopes(c.Scope), scope) {
			continue
		}
		key := c.Key
		if key == "" {
			key = "x menu"
		}
		customRows = append(customRows, item{title: key + "  " + c.Label, detail: c.Scope + " · " + c.Mode, pick: action(key, c.Scope == "global" || slices.Contains(commandScopes(c.Scope), scope), func() { a.custom(c) })})
	}
	section("External / Custom Commands", customRows)
	for _, p := range []pane{status, files, workspaceBrowser, bookmarks, bookmarkHistory, changes, operationHistory, history, nativeHistory, preview, revisionBrowser} {
		if p != scope && !m.helpAll && m.query == "" {
			continue
		}
		var rows []item
		if p == preview {
			rows = append(rows, item{title: "j/k  Next/previous diff hunk, wraps (↑/↓ move by line)"},
				item{title: "In lj: Space marks a hunk header or +/- line, v starts a range, c commits marks, Esc keeps marks; Esc in Files clears line marks"})
		}
		for _, b := range a.bindings {
			if b.scope == p && !strings.HasPrefix(b.label, "Custom: ") {
				rows = append(rows, item{title: b.key + "  " + b.label, detail: paneNames[p], pick: action(b.key, p == scope, b.run)})
			}
		}
		name := paneNames[p]
		if p == nativeHistory {
			name = "Evolution"
		}
		if p == bookmarks {
			name = "Bookmarks / Remotes / Tags"
		}
		section(name, rows)
	}
	a.renderMenu()
}
func (a *app) stepPreview(delta int) {
	if a.filter(preview) != "" {
		a.stepText(delta)
		return
	}
	if n := len(a.previewFiles); n > 0 {
		s, last := a.textCursor(a.previewView)
		i := headerIndex(a.previewFiles, s.cursor)
		line := a.previewFiles[(i+delta+n)%n]
		if a.picking != nil {
			h, _ := slices.BinarySearch(a.previewHunks, line)
			if h < len(a.previewHunks) && a.previewFiles[headerIndex(a.previewFiles, a.previewHunks[h])] == line {
				line = a.previewHunks[h]
			}
		}
		a.jumpPreview(s, last, line)
	}
}

func (a *app) stepText(delta int) {
	if a.filter(a.focus) != "" {
		a.textMatch[a.focus] += delta
		a.showTextMatch(a.focus, a.view(a.focus).(*tview.TextView))
	}
}
func (a *app) switchTab(delta int) {
	if r := a.ref(); r.Name != "" || a.workingCopyRow() {
		a.lastRef[a.tab] = r.Key()
	}
	a.tab = (a.tab + delta + 3) % 3
	a.refsShown = nil
	a.renderRefs()
	a.titles()
	a.requestPreview()
	a.loadBookmarkDistances()
}
func overlaps(a, b pane) bool { return a == global || b == global || a == b }

func commandScopes(scope string) []pane {
	switch scope {
	case "changes":
		return []pane{changes, bookmarkHistory}
	case "bookmarks":
		return []pane{bookmarks}
	default:
		return []pane{global}
	}
}
func (a *app) loadCommands(commands []config.Command) {
	reserved := map[string]bool{"j": true, "k": true, "<c-j>": true}
	for _, c := range commands {
		scopes := commandScopes(c.Scope)
		if c.Key != "" {
			key := c.Key
			if len(key) == 5 && key[:3] == "<c-" {
				key = ctrlKeyName(rune(key[3]))
			}
			conflict := reserved[c.Key]
			for _, b := range a.bindings {
				if key == b.key && slices.ContainsFunc(scopes, func(scope pane) bool { return overlaps(scope, b.scope) }) {
					conflict = true
					break
				}
			}
			if conflict {
				a.warning += " Custom binding conflict; command available in x menu."
				c.Key = ""
			} else {
				c.Key = key
			}
		}
		a.commands = append(a.commands, c)
		if c.Key != "" {
			for _, scope := range scopes {
				a.bindings = append(a.bindings, binding{c.Key, "Custom: " + c.Label, scope, func() { a.custom(c) }})
			}
		}
	}
}
func (a *app) customArgs(c config.Command) ([]string, bool) {
	values := map[string]string{"repo_root": a.runner.Root}
	for _, input := range c.Inputs {
		values[input.Name] = "{" + input.Name + "}"
	}
	if a.focus == bookmarks || a.focus == changes || a.focus == preview {
		revision := a.selectedRevision()
		values["commit_id"], values["change_id"] = revision.ID, revision.Change
	}
	var ids []string
	base, head := "", ""
	switch a.bindingScope() {
	case revisionBrowser:
		current := a.revisionFiles[a.focus].revision
		if len(current.Parents) > 0 {
			base, head = current.Parents[0], current.ID
		}
	case changes, bookmarkHistory:
		rows := a.markedChangeRows(a.focus)
		for _, row := range rows {
			ids = append(ids, row.Change)
		}
		if len(rows) > 0 {
			base, head = rows[len(rows)-1].ID, rows[0].ID
		} else if current := a.changeInPane(a.focus); len(current.Parents) > 0 {
			base, head = current.Parents[0], current.ID
		}
	case bookmarks:
		r := a.ref()
		values["remote"] = r.Remote
		if a.tab != 2 {
			values["bookmark"] = r.Name
			if wc := a.snapshot.Working(); !r.Conflict && len(wc.Parents) == 1 {
				base, head = r.Target, wc.Parents[0]
			}
		}
	case files:
		if wc := a.snapshot.Working(); len(wc.Parents) == 1 {
			base, head = wc.Parents[0], wc.ID
		}
	}
	values["diff_base"], values["diff_head"] = base, head
	return c.Expand(values, ids...)
}
func (a *app) customMenu() {
	var rows []item
	for _, c := range a.commands {
		if c.Scope != "global" && !slices.Contains(commandScopes(c.Scope), a.bindingScope()) {
			continue
		}
		if _, ok := a.customArgs(c); ok {
			rows = append(rows, item{title: c.Label + " (" + c.Mode + ")", markup: tview.Escape(jj.Clean(c.Label)) + " [gray](" + tview.Escape(jj.Clean(c.Mode)) + ")[-]", pick: func() { a.custom(c) }})
		}
	}
	a.openOverlayMenu("Custom Commands", rows)
}
func (a *app) custom(c config.Command) {
	argv, ok := a.customArgs(c)
	if !ok {
		a.warn("Custom command needs a selection")
		return
	}
	if a.deferAction(c.Label, func() bool {
		current, ok := a.customArgs(c)
		return ok && slices.Equal(current, argv)
	}, func() { a.custom(c) }) {
		return
	}
	if len(c.Inputs) > 0 {
		a.customInputs(c, argv)
		return
	}
	a.runCustom(c, argv)
}

func (a *app) runCustom(c config.Command, argv []string) {
	var next func(jj.Result)
	if c.Mode == "log" {
		next = func(r jj.Result) {
			if r.Err != nil {
				a.refresh("Command failed; see command log", "red")
				return
			}
			a.refresh("Command completed", "green")
		}
	}
	a.execute(c.Mode == "terminal", true, nil, nil, next, c.Label, argv)
}

func (a *app) customInputs(c config.Command, argv []string) {
	if a.deferAction(c.Label, nil, func() { a.customInputs(c, argv) }) {
		return
	}
	root, working := a.runner.Root, a.snapshot.Working().ID
	values := map[string]string{}
	var step func(int)
	step = func(index int) {
		if a.runner.Root != root || a.snapshot.Working().ID != working {
			a.warn("Workspace changed; run the custom command again")
			return
		}
		if index == len(c.Inputs) {
			args := append([]string(nil), argv...)
			for i, arg := range args {
				if value, ok := values[arg]; ok {
					args[i] = value
				}
			}
			a.confirm("Run "+c.Label+"?", a.runner.Redact(jj.Shell(args)), func() {
				if a.runner.Root != root || a.snapshot.Working().ID != working {
					a.warn("Workspace changed; run the custom command again")
					return
				}
				a.runCustom(c, args)
			})
			return
		}
		input := c.Inputs[index]
		pick := func(value string) {
			values["{"+input.Name+"}"] = value
			step(index + 1)
		}
		if input.Type == "revision" {
			a.chooseTarget(input.Title, a.snapshot.Working().ID, func(c jj.Change) { pick(c.ID) })
			a.modal.overlayHeight = min(12, a.modal.view.GetItemCount()+2)
			a.showMenu()
			return
		}
		if input.Type == "file" {
			a.customFileInput(input.Title, working, pick)
			return
		}
		var rows []item
		for _, ref := range a.snapshot.Bookmarks {
			if ref.Remote != "" || ref.Conflict || ref.Target == "" {
				continue
			}
			rows = append(rows, item{title: ref.Name, pick: func() { pick(ref.Name) }})
		}
		a.openOverlayMenu(input.Title, rows)
	}
	step(0)
}

func (a *app) customFileInput(title, revision string, pick func(string)) {
	if a.deferAction("Load command files", nil, func() { a.customFileInput(title, revision, pick) }) {
		return
	}
	root, focus := a.runner.Root, a.focus
	a.openOverlayMenu(title, []item{{title: "Loading files…"}})
	menu := a.modal
	a.background(func() func() {
		result := a.runner.TreeFiles(revision)
		files, err := jj.DecodeFiles(result)
		return func() {
			a.record(result)
			if a.modal != menu || a.input != nil || a.runner.Root != root || a.focus != focus || a.snapshot.Working().ID != revision {
				return
			}
			if err != nil {
				a.closeMenu()
				a.warn("Could not load files; see Command Log")
				return
			}
			menu.rows = nil
			for _, file := range files {
				menu.rows = append(menu.rows, item{title: file.Path, pick: func() { pick(file.Path) }})
			}
			if len(menu.rows) == 0 {
				menu.rows = []item{{title: "No tracked files in the working-copy revision"}}
			}
			a.renderMenu()
		}
	})
}

func (a *app) handleListNavigation(key string) bool {
	var list *styledList
	if a.modal != nil {
		list = a.modal.view
	} else {
		list, _ = a.view(a.focus).(*styledList)
	}
	if a.rangeList != nil && (a.rangeList != list || list.generation != a.rangeGeneration || list.copyText() != a.rangeContents) {
		a.rangeList = nil
	}
	if list == nil {
		return false
	}
	scope := a.bindingScope()
	selectable := a.modal == nil && (scope == files || scope == revisionBrowser || scope == changes || scope == bookmarkHistory)
	if key == "Esc" && a.rangeList == list {
		a.rangeList = nil
		a.titles()
		return true
	}
	if key == "v" && selectable {
		if a.rangeList == list {
			a.rangeList = nil
		} else {
			row := list.GetCurrentItem()
			var marks map[string]bool
			if b := a.browser(a.focus); b != nil {
				if row < 0 || row >= len(b.rows) {
					return true
				}
				marks = b.marked
			} else {
				_, shown := a.revisionList(a.focus)
				if row < 0 || row >= len(shown) {
					return true
				}
				marks = *a.revisionMarks(a.focus)
			}
			a.changeRangeAdded = nil
			a.rangeList, a.rangeAnchor = list, row
			a.rangeMarks = make(map[string]bool, len(marks))
			for id, marked := range marks {
				a.rangeMarks[id] = marked
			}
			a.applyListRange(list, row)
		}
		a.titles()
		return true
	}
	arrow := tcell.Key(0)
	switch key {
	case ",":
		arrow = tcell.KeyPgUp
	case ".":
		arrow = tcell.KeyPgDn
	case "<":
		arrow = tcell.KeyHome
	case ">":
		arrow = tcell.KeyEnd
	case "j", "↓":
		arrow = tcell.KeyDown
	case "k", "↑":
		arrow = tcell.KeyUp
	case "J", "Shift+↓":
		if a.rangeList == list {
			arrow = tcell.KeyDown
		}
	case "K", "Shift+↑":
		if a.rangeList == list {
			arrow = tcell.KeyUp
		}
	case "PgDn":
		arrow = tcell.KeyPgDn
	case "PgUp":
		arrow = tcell.KeyPgUp
	case "Home":
		arrow = tcell.KeyHome
	case "End":
		arrow = tcell.KeyEnd
	}
	if arrow == 0 {
		if key == "Space" {
			a.rangeList = nil
		}
		return false
	}
	if key != "," && key != "." && key != "<" && key != ">" && a.rangeList != list {
		return false
	}
	if a.rangeList != list {
		list.InputHandler()(tcell.NewEventKey(arrow, 0, 0), func(tview.Primitive) {})
		return true
	}
	row := list.GetCurrentItem()
	_, _, _, height := list.GetInnerRect()
	page := max(1, height)
	switch arrow {
	case tcell.KeyDown:
		row++
	case tcell.KeyUp:
		row--
	case tcell.KeyPgDn:
		row += page
	case tcell.KeyPgUp:
		row -= page
	case tcell.KeyHome:
		row = 0
	case tcell.KeyEnd:
		row = list.GetItemCount() - 1
	}
	a.applyListRange(list, row)
	return true
}

func (a *app) applyListRange(list *styledList, cursor int) {
	if b := a.browser(a.focus); b != nil {
		cursor = min(max(0, cursor), len(b.rows)-1)
		if cursor < 0 {
			return
		}
		clear(b.marked)
		for id, marked := range a.rangeMarks {
			b.marked[id] = marked
		}
		for row := min(a.rangeAnchor, cursor); row <= max(a.rangeAnchor, cursor); row++ {
			for _, path := range b.rows[row].members {
				b.marked[path] = true
			}
		}
		offset, horizontal := list.GetOffset()
		b.render()
		list.SetCurrentItem(cursor)
		list.SetOffset(offset, horizontal)
	} else {
		_, shown := a.revisionList(a.focus)
		cursor = min(max(0, cursor), len(shown)-1)
		if cursor < 0 {
			return
		}
		marks := a.revisionMarks(a.focus)
		for row, c := range shown {
			marked := a.rangeMarks[c.ID] || row >= min(a.rangeAnchor, cursor) && row <= max(a.rangeAnchor, cursor)
			setChangeMark(list, marks, row, c.ID, marked)
		}
		list.SetCurrentItem(cursor)
	}
	a.rangeContents = list.copyText()
	a.rangeGeneration = list.generation
	a.titles()
}
