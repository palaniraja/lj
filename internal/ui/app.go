package ui

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"lj/internal/config"
	"lj/internal/jj"
)

type panel interface {
	tview.Primitive
	SetBorder(bool) *tview.Box
}

type pane int

const (
	preview pane = iota
	status
	files
	bookmarks
	changes
	history
	global
	revisionBrowser
	bookmarkHistory
	nativeHistory
	operationHistory
	workspaceBrowser
)

var paneNames = [...]string{"Preview", "Status", "Files", "Bookmarks", "Changes", "Command Log", "Global", "Revision Files", "Bookmark History", "Repository History", "Operation Log", "Workspaces"}

type app struct {
	screen                                        *tview.Application
	clipboard                                     func(string) error
	pages                                         *tview.Pages
	root, body, left, right                       *tview.Flex
	footer                                        *tview.TextView
	statusView, previewView                       *tview.TextView
	refs, journal                                 *styledList
	log                                           *styledList
	views                                         [global]panel
	runner                                        jj.Runner
	historyBatch                                  int
	follow                                        config.BookmarkSettings
	followUntil                                   time.Time
	editors                                       config.EditorSettings
	commands                                      []config.Command
	bindings                                      []binding
	snapshot                                      jj.Snapshot
	bookmarkDistances                             [2]map[string]jj.RefDistance
	upstreamDistances                             map[string][]jj.UpstreamDistance
	distanceGeneration                            uint64
	distanceRequested                             [2]bool
	focus, source                                 pane
	tab                                           int
	remote                                        string
	filters                                       [global]string
	workspacesActive                              bool
	workspaceList                                 *styledList
	workspacesShown                               []jj.Workspace
	workspaceQuery                                string
	workingFiles                                  *fileBrowser
	revisionFiles                                 [global]*fileBrowser
	operationLog, evolutionLog                    nativeLog
	refHistory                                    *changeHistory
	commitFilter                                  *commitFilter
	reviewList                                    panel
	reviewPath                                    string
	afterRead                                     func()
	pendingLabel, workLabel                       string
	pendingValid                                  func() bool
	blockedMessage                                string
	loadingPreview                                bool
	refsShown                                     []jj.Ref
	changesShown                                  []jj.Change
	compactChanges                                bool
	minimized                                     [global]bool
	foldedAt                                      string
	foldedCount                                   int
	foldedChanges                                 []jj.Change
	markedChanges                                 map[string]bool
	changeRangeAdded                              map[int]bool
	changeRangeAnchor, changeRangeCursor          int
	modal                                         *menu
	leaveWorkspace                                func(string)
	input                                         tview.Primitive
	message, messageColor, warning                string
	narrow, zoomed, diff, busy, working, quitting bool
	height                                        int
	weights                                       sideSizes
	fileWeight                                    int
	requested, squashFocus                        string
	commitDraft                                   string
	lastChange                                    string
	lastRef                                       [3]string
	statusText, previewText                       string
	previewFiles, previewHunks                    []int
	previewWorking                                bool
	picking                                       *hunkPicker
	textMatch                                     [global]int
	matches                                       [global][]textMatchRange
	searchOrigin                                  [global]textSelection
	textSelection                                 [global]textSelection
	rangeList                                     *styledList
	rangeAnchor                                   int
	rangeContents                                 string
	rangeGeneration                               uint64
	rangeMarks                                    map[string]bool
	entries                                       []logEntry
	showReads                                     bool
	journalWidth, footerWidth                     int
}

type keyboardTTY struct {
	tcell.Tty
	protocol string
}

func (t keyboardTTY) Write(p []byte) (int, error) {
	var modes map[string]string
	switch string(p) {
	case "\x1b[>4;2m\x1b[>1u\x1b[?9001h":
		modes = map[string]string{"xterm": "\x1b[>4;2m", "kitty": "\x1b[>1u", "win32": "\x1b[?9001h"}
	case "\x1b[?9001l\x1b[<u\x1b[>4;0m":
		modes = map[string]string{"xterm": "\x1b[>4;0m", "kitty": "\x1b[<u", "win32": "\x1b[?9001l"}
	}
	if modes == nil {
		return t.Tty.Write(p)
	}
	if seq := modes[t.protocol]; seq != "" {
		if _, err := t.Tty.Write([]byte(seq)); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

type keyboardScreen struct {
	tcell.Screen
	initErr          error
	pasting, afterCR bool
}

func (s *keyboardScreen) PollEvent() tcell.Event {
	for {
		event := s.Screen.PollEvent()
		switch e := event.(type) {
		case *tcell.EventPaste:
			s.pasting, s.afterCR = e.Start(), false
		case *tcell.EventKey:
			if !s.pasting {
				return e
			}
			if e.Key() == tcell.KeyLF || e.Key() == tcell.KeyCtrlJ {
				if s.afterCR {
					s.afterCR = false
					continue
				}
				return tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone)
			}
			s.afterCR = e.Key() == tcell.KeyEnter
		}
		return event
	}
}

func (s *keyboardScreen) Init() error {
	s.initErr = s.Screen.Init()
	return s.initErr
}

func configureKeyboard(app *tview.Application) error {
	protocol := os.Getenv("TCELL_KEYBOARD_PROTOCOL")
	switch protocol {
	case "":
		protocol = "xterm"
	case "xterm", "kitty", "legacy", "win32":
	default:
		screen, err := tcell.NewScreen()
		if err != nil {
			return err
		}
		wrapped := &keyboardScreen{Screen: screen}
		app.SetScreen(wrapped)
		return wrapped.initErr
	}
	tty, err := tcell.NewDevTty()
	if err != nil {
		return err
	}
	screen, err := tcell.NewTerminfoScreenFromTty(keyboardTTY{Tty: tty, protocol: protocol})
	if err != nil {
		tty.Close()
		return err
	}
	wrapped := &keyboardScreen{Screen: screen}
	app.SetScreen(wrapped)
	if wrapped.initErr != nil {
		tty.Close()
	}
	return wrapped.initErr
}

func Run(runner jj.Runner, settings config.Settings, warning error, version string, leaveWorkspace func(string)) error {
	configureSelection(settings.Selection)
	configureColors(settings.Colors)
	runner.Control = &jj.CommandControl{}
	a := &app{runner: runner, focus: files, source: files, leaveWorkspace: leaveWorkspace, editors: settings.UI, follow: settings.Bookmarks, historyBatch: runner.HistoryLimit}
	if a.historyBatch <= 0 {
		a.historyBatch = jj.DefaultHistoryLimit
	}
	a.screen = tview.NewApplication()
	a.pages = tview.NewPages()
	a.root = tview.NewFlex().SetDirection(tview.FlexRow)
	a.body = tview.NewFlex()
	a.left = tview.NewFlex().SetDirection(tview.FlexRow)
	a.right = tview.NewFlex().SetDirection(tview.FlexRow)
	a.footer = tview.NewTextView().SetWrap(false).SetDynamicColors(true).SetTextColor(tcell.ColorDefault)
	a.statusView = textView().SetDynamicColors(true)
	a.previewView = textView().SetDynamicColors(true)
	a.refs = listView(false)
	a.log = revisionListView()
	a.initCommandLog(version)
	a.workingFiles = a.newFileBrowser(files, "No working-copy changes")
	a.views = [global]panel{preview: a.previewView, status: a.statusView, files: a.workingFiles.list, bookmarks: a.refs, changes: a.log, history: a.journal}
	a.bindings = a.defaultBindings()
	if warning != nil {
		a.warning = strings.ReplaceAll(warning.Error(), "\n", "; ")
	}
	a.loadCommands(settings.Commands)
	a.refs.SetChangedFunc(func(int, string, string, rune) { a.requestPreview() })
	a.log.SetChangedFunc(func(int, string, string, rune) { a.requestPreview() })
	a.root.AddItem(a.body, 0, 1, true).AddItem(a.footer, 1, 0, false)
	a.pages.AddPage("main", a.root, true, true)
	a.layout()
	a.screen.SetRoot(a.pages, true).SetInputCapture(a.keys).SetMouseCapture(a.mouse).SetAfterDrawFunc(a.drawTextSelection)
	a.setFocus(files)
	started := false
	a.screen.SetBeforeDrawFunc(func(s tcell.Screen) bool {
		a.clipboard = func(text string) error { return writeClipboard(s, text) }
		w, h := s.Size()
		if a.focus == preview && len(a.previewFiles) > 0 && !a.minimized[preview] {
			a.updatePreviewTitle()
		}
		a.footerWidth = w
		a.footer.SetText(a.footerText())
		small := w < 72 || h < 20
		if a.narrow != small || a.height != h || a.weights != a.sideSizes() || a.fileWeight != a.filesWeight() {
			a.narrow, a.height = small, h
			a.layout()
		}
		if !started {
			started = true
			a.refresh("Ready", "green")
		}
		return false
	})
	if err := configureKeyboard(a.screen); err != nil {
		return err
	}
	return runScreen(a.screen)
}

func runScreen(screen *tview.Application) error {
	return screen.EnableMouse(true).EnablePaste(true).Run()
}

func textView() *tview.TextView { return tview.NewTextView().SetScrollable(true).SetWrap(false) }

type styledList struct {
	copySelection          bool
	copyAnchor, copyCursor int
	copyContents           string
	markedRows             map[int]bool
	generation             uint64
	*tview.List
	secondary     bool
	revisions     bool
	focusOnly     bool
	selectedStyle tcell.Style
	search        *regexp.Regexp
	beforeSearch  string
	searchRow     int
}

func (list *styledList) Clear() *styledList {
	list.markedRows = nil
	list.generation++
	list.List.Clear()
	return list
}

func (list *styledList) ShowSecondaryText(show bool) *styledList {
	list.secondary = show
	list.List.ShowSecondaryText(show)
	return list
}

func (list *styledList) SetSelectedStyle(style tcell.Style) *styledList {
	list.selectedStyle = style
	list.List.SetSelectedStyle(style)
	return list
}

func (list *styledList) SetSelectedFocusOnly(focusOnly bool) *styledList {
	list.focusOnly = focusOnly
	list.List.SetSelectedFocusOnly(focusOnly)
	return list
}

func (list *styledList) MouseHandler() func(tview.MouseAction, *tcell.EventMouse, func(tview.Primitive)) (bool, tview.Primitive) {
	return func(action tview.MouseAction, event *tcell.EventMouse, setFocus func(tview.Primitive)) (bool, tview.Primitive) {
		if !list.InRect(event.Position()) {
			return false, nil
		}
		if action == tview.MouseScrollUp || action == tview.MouseScrollDown {
			delta := 1
			if action == tview.MouseScrollUp {
				delta = -1
			}
			if count := list.GetItemCount(); count > 0 {
				list.SetCurrentItem(max(0, min(count-1, list.GetCurrentItem()+delta)))
			}
			return true, nil
		}
		return list.List.MouseHandler()(action, event, func(p tview.Primitive) {
			if p == list.List {
				p = list
			}
			setFocus(p)
		})
	}
}

func (list *styledList) rememberSelection() {
	list.beforeSearch = ""
	list.searchRow = list.GetCurrentItem()
	if list.searchRow >= 0 && list.searchRow < list.GetItemCount() {
		list.beforeSearch, _ = list.GetItemText(list.searchRow)
	}
}

func (list *styledList) restoreSelection() {
	label := list.beforeSearch
	list.beforeSearch = ""
	if label == "" {
		return
	}
	for i := 0; i < list.GetItemCount(); i++ {
		row := (list.searchRow + i) % list.GetItemCount()
		if text, _ := list.GetItemText(row); text == label {
			list.SetCurrentItem(row)
			return
		}
	}
}

func (list *styledList) setSearch(query string) {
	if query == "" {
		list.search = nil
	} else if pattern := searchPattern(query); list.search == nil || list.search.String() != pattern {
		list.search = regexp.MustCompile(pattern)
	}
}

func (list *styledList) highlightSearch(screen tcell.Screen) {
	x, y, width, height := list.GetInnerRect()
	var text strings.Builder
	for row := y; row < y+height; row++ {
		if row > y {
			text.WriteByte('\n')
		}
		for col := x; col < x+width; {
			r, combining, _, cells := screen.GetContent(col, row)
			text.WriteRune(r)
			for _, mark := range combining {
				text.WriteRune(mark)
			}
			col += max(1, cells)
		}
	}
	drawMatches(screen, findMatches(text.String(), list.search), -1, x, y, width, height, 0, 0)
}

func (list *styledList) Draw(screen tcell.Screen) {
	list.List.SetSelectedStyle(tcell.StyleDefault)
	list.List.Draw(screen)
	if last := list.GetItemCount() - 1; last >= 0 {
		if label, _ := list.GetItemText(last); label == loadMoreHistoryLabel {
			x, y, width, height := list.GetInnerRect()
			offset, _ := list.GetOffset()
			row := last - offset
			if list.secondary {
				row *= 2
			}
			if row >= 0 && row < height {
				for col := x; col < x+width; col++ {
					screen.SetContent(col, y+row, ' ', nil, tcell.StyleDefault)
				}
				tview.Print(screen, label, x, y+row, width, tview.AlignCenter, tcell.ColorDefault)
			}
		}
	}
	list.List.SetSelectedStyle(list.selectedStyle)
	if list.search != nil {
		defer list.highlightSearch(screen)
	}
	if list.GetItemCount() == 0 || list.focusOnly && !list.HasFocus() {
		return
	}
	_, background, _ := list.selectedStyle.Decompose()
	x, top, width, height := list.GetInnerRect()
	offset, _ := list.GetOffset()
	lines := 1
	if list.secondary {
		lines = 2
	}
	screenWidth, screenHeight := screen.Size()
	if list.copySelection && list.copyContents != list.copyText() {
		list.copySelection = false
	}
	for i, y := offset, top; i < list.GetItemCount() && y < top+height; i, y = i+1, y+lines {
		label, _ := list.GetItemText(i)
		marked := list.markedRows[i] || list.revisions && strings.HasPrefix(label, markedChangePrefix)
		copySelected := list.copySelection && i >= min(list.copyAnchor, list.copyCursor) && i <= max(list.copyAnchor, list.copyCursor)
		selected := i == list.GetCurrentItem() && background != tcell.ColorDefault
		if !marked && !selected && !copySelected {
			continue
		}
		rowBackground := markedBackground
		if copySelected {
			rowBackground = cursorBackground
		}
		if selected {
			rowBackground = background
		}
		for row := max(y, top, 0); row < min(y+lines, top+height, screenHeight); row++ {
			for col := max(x, 0); col < min(x+width, screenWidth); col++ {
				main, combining, style, _ := screen.GetContent(col, row)
				screen.SetContent(col, row, main, combining, style.Background(rowBackground).Reverse(false))
			}
		}
	}
}

func listView(details bool) *styledList {
	list := &styledList{
		List: tview.NewList().SetHighlightFullLine(true).
			SetMainTextColor(tcell.ColorDefault).SetSecondaryTextColor(tcell.ColorDefault),
	}
	list.ShowSecondaryText(details)
	list.SetSelectedStyle(selectionStyle(true))
	return list
}

type sideSizes struct{ status, bookmarks, changes int }

func expandedSideSizes(active pane, height, refRows, changeRows int) sideSizes {
	sizes := sideSizes{4, 2, 3}
	remaining := height - 1 - sizes.status
	normalRefs := remaining * 2 / 5
	minimum := 4
	switch active {
	case bookmarks:
		if refRows > normalRefs-2 && remaining >= 3*minimum {
			sizes.bookmarks, sizes.changes = 4, 2
		}
	case changes:
		if changeRows > remaining-normalRefs-2 && remaining >= 3*minimum {
			sizes.bookmarks, sizes.changes = 2, 5
		}
	}
	return sizes
}

func (a *app) sideSizes() sideSizes {
	rows, refs := len(a.changesShown), len(a.refsShown)
	if a.refHistory != nil {
		refs = len(a.refHistory.shown)
	}
	if b := a.revisionFiles[bookmarks]; b != nil {
		refs = len(b.rows)
	}
	if b := a.revisionFiles[changes]; b != nil {
		rows = len(b.rows)
	}
	sizes := expandedSideSizes(a.focus, a.height, refs, rows)
	if a.snapshot.Diagnostics != "" && !a.snapshot.Stale {
		sizes.status = min(8, max(4, a.height/3))
		if snapshotSizeSummary(a.snapshot) != "" {
			sizes.status = 5
		}
	}
	return sizes
}

func (a *app) filesWeight() int {
	if a.focus == files && len(a.workingFiles.rows) > max(1, (a.height-1-a.weights.status)/3-2) {
		return 5
	}
	return 3
}

func (a *app) view(p pane) panel {
	if p == files && a.workspacesActive {
		return a.workspaceList
	}
	if log := a.nativeLog(p); log != nil {
		if p == changes {
			return log.list
		}
		return log.view
	}
	if b := a.browser(p); b != nil {
		return b.list
	}
	if p == bookmarks && a.refHistory != nil {
		return a.refHistory.list
	}
	return a.views[p]
}

func (a *app) historySplit() (pane, bool) {
	p := a.source
	if a.focus != preview {
		p = a.focus
	}
	return p, a.reviewList != nil || a.historyFilter(p) != nil
}

func (a *app) layout() {
	a.weights = a.sideSizes()
	a.fileWeight = a.filesWeight()
	a.body.Clear()
	a.left.Clear()
	a.right.Clear()
	if p, filtered := a.historySplit(); filtered {
		a.body.AddItem(a.view(p), 0, 2, a.focus != preview).AddItem(a.view(preview), 0, 3, a.focus == preview)
		return
	}
	if a.narrow || a.zoomed {
		a.body.AddItem(a.view(a.focus), 0, 1, true)
		return
	}
	add := func(column *tview.Flex, p pane, height, weight int) {
		if a.minimized[p] {
			height, weight = 2, 0
		}
		column.AddItem(a.view(p), height, weight, p == files || p == preview)
	}
	add(a.left, status, a.weights.status, 0)
	add(a.left, files, 0, a.fileWeight)
	add(a.left, bookmarks, 0, a.weights.bookmarks)
	add(a.left, changes, 0, a.weights.changes)
	logWeight := 1
	if a.focus == history {
		logWeight = 3
	}
	add(a.right, preview, 0, 3)
	add(a.right, history, 0, logWeight)
	a.body.AddItem(a.left, 0, 2, true).AddItem(a.right, 0, 3, false)
}
func (a *app) paneVisible(p pane) bool {
	if owner, filtered := a.historySplit(); filtered {
		return p == owner || p == preview
	}
	return !(a.narrow || a.zoomed) || p == a.focus
}

func (a *app) mouse(event *tcell.EventMouse, action tview.MouseAction) (*tcell.EventMouse, tview.MouseAction) {
	if a.modal != nil || a.input != nil {
		return event, action
	}
	if action != tview.MouseLeftClick && action != tview.MouseScrollUp && action != tview.MouseScrollDown && action != tview.MouseScrollLeft && action != tview.MouseScrollRight {
		return event, action
	}
	x, y := event.Position()
	for p := preview; p < global; p++ {
		if !a.paneVisible(p) {
			continue
		}
		view := a.view(p)
		left, top, width, height := view.GetRect()
		if x < left || x >= left+width || y < top || y >= top+height {
			continue
		}
		a.rangeList = nil
		if a.focus != p {
			a.changeRangeAdded = nil
			a.focus = p
			if p == files || p == bookmarks || p == changes {
				a.source = p
			}
		}
		if handler := view.MouseHandler(); handler != nil {
			handler(action, event, func(tview.Primitive) { a.screen.SetFocus(view) })
		}
		a.screen.SetFocus(view)
		a.titles()
		a.requestPreview()
		return nil, tview.MouseConsumed
	}
	return event, action
}

func (a *app) setFocus(p pane) {
	if p != preview && a.picking != nil {
		a.reviewList = a.picking.review
		a.picking = nil
		a.requested = ""
	}
	if a.reviewList != nil && p != preview && a.view(p) != a.reviewList {
		a.reviewList = nil
	}
	a.rangeList = nil
	if a.focus != p {
		a.changeRangeAdded = nil
	}
	a.focus = p
	if p == bookmarks || p == changes || p == files {
		a.source = p
	}
	a.layout()
	a.screen.SetFocus(a.view(p))
	a.titles()
	a.requestPreview()
}

var cursorBackground = tcell.PaletteColor(238)
var markedBackground = tcell.PaletteColor(234)

var uiColors = map[string]tcell.Color{"active_border": tcell.ColorGreen, "inactive_border": tcell.ColorGray, "search": tcell.ColorAqua, "metadata": tcell.ColorGray}
var badgeColor = "yellow"
var badgeDim = true

func configureColors(colors map[string]any) {
	uiColors = map[string]tcell.Color{"active_border": tcell.ColorGreen, "inactive_border": tcell.ColorGray, "search": tcell.ColorAqua, "metadata": tcell.ColorGray}
	badgeColor, badgeDim = "yellow", true
	for role, value := range colors {
		if role == "badge_dim" {
			badgeDim, _ = value.(bool)
			continue
		}
		color, ok := config.Color(value)
		if !ok {
			continue
		}
		switch role {
		case "badge":
			badgeColor = color.String()
		case "cursor_background":
			cursorBackground = color
		case "marked_background":
			markedBackground = color
		default:
			uiColors[role] = color
		}
	}
}

func badgeTag() string {
	if badgeDim {
		return "[" + badgeColor + "::d]"
	}
	return "[" + badgeColor + "::-]"
}

func configureSelection(settings config.SelectionSettings) {
	cursorBackground, markedBackground = tcell.PaletteColor(238), tcell.PaletteColor(234)
	if settings.Cursor != nil {
		cursorBackground = tcell.PaletteColor(*settings.Cursor)
	}
	if settings.Marked != nil {
		markedBackground = tcell.PaletteColor(*settings.Marked)
	}
}

func selectionStyle(active bool) tcell.Style {
	if active {
		return tcell.StyleDefault.Background(cursorBackground)
	}
	return tcell.StyleDefault
}

func stylePanel(view panel, title string, active, searching bool) {
	stylePanelMarkup(view, tview.Escape(jj.Clean(title)), active, searching)
}

func stylePanelMarkup(view panel, title string, active, searching bool) *tview.Box {
	box := view.SetBorder(true)
	box.SetTitleAlign(tview.AlignLeft).SetTitle(" " + title + " ")
	styleBorder(box, active, searching)
	if list, ok := view.(*styledList); ok {
		list.SetSelectedStyle(selectionStyle(active))
	}
	return box
}

func init() {
	tview.Styles.PrimitiveBackgroundColor = tcell.ColorDefault
	tview.Borders.TopLeft, tview.Borders.TopRight = '╭', '╮'
	tview.Borders.BottomLeft, tview.Borders.BottomRight = '╰', '╯'
	tview.Borders.HorizontalFocus = tview.Borders.Horizontal
	tview.Borders.VerticalFocus = tview.Borders.Vertical
	tview.Borders.TopLeftFocus = tview.Borders.TopLeft
	tview.Borders.TopRightFocus = tview.Borders.TopRight
	tview.Borders.BottomLeftFocus = tview.Borders.BottomLeft
	tview.Borders.BottomRightFocus = tview.Borders.BottomRight
}

func styleBorder(box *tview.Box, active, searching bool) {
	color, attrs := uiColors["inactive_border"], tcell.AttrNone
	if active {
		color, attrs = uiColors["active_border"], tcell.AttrBold
		if searching {
			color = uiColors["search"]
		}
	}
	box.SetBorderColor(color).SetBorderAttributes(attrs).SetTitleColor(color)
}

func (a *app) bookmarkTitle() string {
	tabs := [...]string{"Bookmarks", "Remotes", "Tags"}
	tabs[a.tab] = "[green]" + tabs[a.tab] + "[-]"
	title := tview.Escape("[3]") + "─" + strings.Join(tabs[:], " - ")
	if a.tab == 1 {
		remote := a.remote
		if remote == "" {
			remote = "All"
		}
		title += " · " + tview.Escape(jj.Clean(remote))
	}
	if query := a.filters[bookmarks]; query != "" {
		title += " /" + tview.Escape(jj.Clean(query))
	}
	return title
}

func (a *app) initCommandLog(version string) {
	a.journal = listView(false).SetSelectedFocusOnly(true)
	box := a.journal.Box
	label := " " + tview.Escape(jj.Clean(version)) + " "
	labelWidth := tview.TaggedStringWidth(label)
	box.SetDrawFunc(func(screen tcell.Screen, x, y, width, height int) (int, int, int, int) {
		if height >= 2 && width-2 > tview.TaggedStringWidth(box.GetTitle())+labelWidth {
			tview.Print(screen, label, x+width-1-labelWidth, y, labelWidth, tview.AlignRight, box.GetBorderColor())
		}
		width, height = max(0, width-2), max(0, height-2)
		if a.journalWidth != width {
			a.journalWidth = width
			a.renderHistory()
		}
		return x + 1, y + 1, width, height
	})
}

func (a *app) titles() {
	if a.pendingValid != nil && !a.pendingValid() {
		a.blockedMessage = "Cancelled queued " + a.pendingLabel + ": context changed"
		a.afterRead, a.pendingValid = nil, nil
		a.pendingLabel = ""
	}
	titles := paneNames
	titles[status] += fmt.Sprintf(" (%d)", len(a.snapshot.Files))
	titles[files] += " (@)"
	if a.compactChanges {
		titles[changes] += " · Compact (D)"
	}
	if len(a.markedChanges) > 0 && a.revisionFiles[changes] == nil {
		titles[changes] += fmt.Sprintf(" · %d marked", len(a.markedChanges))
	}
	if a.refHistory != nil {
		ref := a.refHistory.ref
		if ref.Name == "" {
			_, commit := revisionLabels(ref.Revision(), true)
			titles[bookmarks] += " · Revision " + commit
		} else {
			titles[bookmarks] += " · " + tview.Escape(jj.Clean(ref.Display()))
		}
		if n := len(a.refHistory.marked); n != 0 && a.revisionFiles[bookmarks] == nil {
			titles[bookmarks] += fmt.Sprintf(" · %d marked", n)
		}
	}
	for _, p := range []pane{bookmarks, changes} {
		if b := a.revisionFiles[p]; b != nil {
			mode := "diff"
			if b.tree {
				mode = "tree"
			}
			id, _ := revisionLabels(b.revision, true)
			titles[p] += fmt.Sprintf(" · Files (%s · %s)", id, mode)
		}
	}
	for i := range a.views {
		p := pane(i)
		view := a.view(p)
		if b := a.browser(p); b != nil && len(b.partial) > 0 {
			titles[i] += fmt.Sprintf(" · %d lines", b.markedLines())
		}
		if b := a.browser(p); b != nil && len(b.marked) != 0 {
			titles[i] += fmt.Sprintf(" · %d marked", len(b.marked))
		}
		if b := a.revisionFiles[p]; b == nil {
			if filter := a.historyFilter(p); filter != nil {
				if p == changes && filter.ref.Name != "" {
					titles[i] += " · " + tview.Escape(jj.Clean(filter.ref.Display()))
				}
				titles[i] += " · " + filter.kind + ": " + tview.Escape(jj.Clean(filter.value))
			}
		}
		active := p == a.focus && a.modal == nil && a.input == nil
		query := a.filter(p)
		if list, ok := view.(*styledList); ok {
			list.setSearch(query)
		}
		searching := query != ""
		if a.minimized[p] && !a.narrow && !a.zoomed {
			stylePanel(view, fmt.Sprintf("[%d] %s · Minimized (-)", p, paneNames[p]), active, searching)
			continue
		}
		if p == files || (p == changes && a.revisionFiles[p] == nil) || p == history {
			names := []string{"Changes", "Operation Log"}
			selected := a.operationLog.active
			if p == files {
				names = []string{"Files", "Workspaces"}
				selected = a.workspacesActive
			}
			if p == history {
				names = []string{"Command Log", "Evolution"}
				selected = a.evolutionLog.active
			}
			index := 0
			if selected {
				index = 1
			}
			names[index] = "[green]" + names[index] + "[-]"
			title := fmt.Sprintf("[%d]─%s", p, strings.Join(names, " - "))
			if !selected {
				title += strings.TrimPrefix(titles[i], paneNames[i])
			}
			if searching {
				title += " /" + tview.Escape(query)
			}
			stylePanelMarkup(view, title, active, searching).SetTitleColor(tcell.ColorDefault)
			continue
		}
		if p == bookmarks && a.refHistory == nil {
			stylePanelMarkup(view, a.bookmarkTitle(), active, searching).SetTitleColor(tcell.ColorDefault)
			continue
		}
		if p == preview && len(a.previewFiles) > 0 {
			a.updatePreviewTitle()
			continue
		}
		title := tview.Escape(fmt.Sprintf("[%d] ", i)) + titles[i]
		if searching {
			title += " /" + tview.Escape(jj.Clean(query))
		}
		stylePanelMarkup(view, title, active, searching)
	}
	if a.modal != nil {
		a.modal.style(a.input == nil)
	}
	a.footer.SetText(a.footerText())
}

func (a *app) footerText() string {
	const separator = " [gray]|[-] "
	var hints []string
	if a.busy || a.working {
		label := a.workLabel
		if label == "" {
			label = "Working"
		}
		hints = append(hints, "[yellow]"+tview.Escape(label)+"…[-]")
	}
	if a.pendingLabel != "" {
		hints = append(hints, "[yellow]Queued: "+tview.Escape(a.pendingLabel)+" (Esc cancels)[-]")
	}
	if a.blockedMessage != "" {
		hints = append(hints, "[yellow]"+tview.Escape(a.blockedMessage)+"[-]")
	}
	if a.busy || a.working {
		hints = append(hints, "Cancel: [aqua]Ctrl+C[-]")
	}
	add := func(action, key string) {
		hints = append(hints, action+": [aqua]"+tview.Escape(key)+"[-]")
	}
	scope := a.bindingScope()
	_, text := a.view(a.focus).(*tview.TextView)
	selecting := text && a.textSelection[a.focus].active || scope == history && a.journal != nil && a.journal.copySelection
	ranging := a.rangeList != nil && a.rangeList == a.view(a.focus)
	searching := a.filter(a.focus) != ""
	_, split := a.historySplit()
	switch {
	case selecting && a.picking != nil:
		add("Mark range", "<space>")
		add("Cancel", "<esc>")
		add("Copy", "y")
	case selecting:
		add("Copy", "y")
		add("Done", "<esc>")
	case ranging:
		add("End range", "v")
	case searching && (a.reviewList == nil || scope == preview):
		if scope == preview {
			add("Matches", "n/p")
		} else if text {
			add("Matches", "n/N")
		}
		add("Clear", "<esc>")
	case a.picking != nil:
		add("Mark", "<space>")
		add("Commit", "c")
		add("Lines", "↑/↓")
		add("Range", "v")
		add("Back", "<esc>")
	case a.reviewList != nil:
		add("Focus", "Tab")
		add("Back", "<esc>")
	case split:
		add("Back", "<esc>")
	}
	if !split && a.minimized[a.focus] {
		add("Expand", "-")
	}
	if !split && a.zoomed {
		add("Unzoom", "z")
	}
	switch scope {
	case files, revisionBrowser:
		b := a.browser(a.focus)
		var row fileRow
		if b != nil {
			row, _ = b.row()
		}
		if row.path == "" || !row.directory() {
			add("Open", "<enter>")
		} else if !searching {
			if b.collapsed[row.path] {
				add("Expand", "<enter>")
			} else {
				add("Collapse", "<enter>")
			}
		}
		if a.reviewList == nil {
			add("Patch", "p")
		}
		add("Mark", "<space>")
		if scope == files {
			add("Commit", "c")
			if b != nil && len(b.partial) > 0 {
				add("Clear lines", "<esc>")
			}
			add("Amend", "a")
			add("Absorb", "A")
			add("Pick hunks", "h")
		} else {
			if b.tree {
				add("Changes", "V")
			} else {
				add("Tree", "V")
			}
			if !split && !searching && !ranging {
				add("Back", "<esc>")
			}
		}
		if !row.directory() {
			add("History", "H")
			add("Edit", "E")
			if row.file.Status == "!" {
				add("Merge", "M")
			}
		}
		add("Find", "/")
		if scope == files {
			add("Filter", "Ctrl+S")
			add("Tabs", "[ ]")
		} else {
			add("Restore→@", "r")
			add("Restore…", "g")
			if b.tree {
				break
			}
			add("Split", "s")
			add("Move→@", "m")
		}
		add("Discard", "d")
	case changes, bookmarkHistory:
		add("Files", "<enter>")
		if a.reviewList == nil {
			add("Patch", "p")
		}
		if scope == bookmarkHistory && !split && !searching && !ranging {
			add("Back", "<esc>")
		}
		add("New", "n")
		add("Edit", "e")
		add("Mark", "<space>")
		add("Find", "/")
		add("Filter", "Ctrl+S")
		add("Summary", "V")
		add("Cherry-pick", "C")
		if scope == changes {
			add("Reword", "r")
			add("Move ↓/↑", "Ctrl+J/K")
			add("Squash", "S")
			add("Split", "s")
			add("Tabs", "[ ]")
			if a.foldedAt != "" {
				add("Expand", "→")
			} else {
				add("Fold", "←")
			}
			add("Details", "D")
			add("Rebase @", "R")
		}
		add("More", "L")
		add("Range", "K/J")
		add("Tag", "T")
		add("Reset", "g")
		if scope == changes {
			add("Abandon", "d")
		}
		for _, c := range a.commands {
			if c.Key != "" && (c.Scope == "global" || c.Scope == "changes") {
				if _, ok := a.customArgs(c); ok {
					add(tview.Escape(jj.Clean(c.Label)), c.Key)
				}
			}
		}
	case bookmarks:
		if a.workingCopyRow() {
			add("Files", "<enter>")
			add("New", "n")
			add("Follow", "t")
		} else {
			add("History", "<enter>")
			add("Checkout", "<space>")
			switch a.tab {
			case 0:
				add("New", "n")
				add("Push", "P")
				add("Rename", "r")
			case 1:
				add("Fetch", "f")
				if a.refs != nil && a.ref().Tracked {
					add("Untrack", "u")
				} else {
					add("Track", "u")
				}
				add("Remotes", "m")
			case 2:
				add("New", "n")
				add("Push", "P")
			}
		}
		add("Find", "/")
		add("Filter", "Ctrl+S")
		add("Tabs", "[ ]")
		add("Summary", "V")
		if !a.workingCopyRow() {
			if a.tab == 0 {
				add("Tug", "t")
				add("Rebase", "R")
				add("Delete/Forget", "d")
			} else if a.tab == 2 {
				add("Delete", "d")
			}
			add("Reset", "g")
		}
	case workspaceBrowser:
		add("Switch", "<space>")
		add("New", "n")
		add("Find", "/")
		add("Tabs", "[ ]")
		add("Update", "U")
		add("Forget", "d")
		add("Delete", "D")
	case status:
		add("Files", "<enter>")
		add("Refresh", "Ctrl+R")
		add("Find", "/")
	case preview:
		if len(a.previewHunks) > 0 && !selecting {
			add("Hunks", "j/k")
			if !searching && a.previewWorking && a.picking == nil {
				add("Pick hunks", "h")
			}
		}
		if !searching && len(a.previewFiles) > 1 {
			add("Files", "n/p")
		}
		if !split && a.browser(a.source) == nil {
			if a.diff {
				add("Summary", "d")
			} else {
				add("Diff", "d")
			}
		}
		if !split && !searching && !selecting {
			add("Back", "<esc>")
		}
		add("Find", "/")
	case history, nativeHistory, operationHistory:
		if scope == history {
			add("Details", "<enter>")
		}
		add("Find", "/")
		if scope == history {
			add("Internal", "i")
		}
		add("Tabs", "[ ]")
		if scope == operationHistory {
			add("Undo last", "u")
			add("Restore", "r")
		}
	}
	if !ranging && (scope == files || scope == revisionBrowser || scope == changes || scope == bookmarkHistory) {
		add("Select", "v")
	}
	if !selecting && (text || scope == history) {
		add("Copy", "y")
		add("Select", "v")
	}
	if !split && !a.zoomed {
		add("Zoom", "z")
	}
	if !split && !a.minimized[a.focus] {
		add("Minimize", "-")
	}
	add("Go to", "@")
	if a.message != "" {
		text := tview.Escape(jj.Clean(a.message))
		if a.messageColor != "" {
			text = "[" + a.messageColor + "]" + text + "[-]"
		}
		if a.footerWidth > 0 {
			const helpWidth = 7
			budget := max(0, a.footerWidth-helpWidth-tview.TaggedStringWidth(separator))
			runes := []rune(jj.Clean(a.message))
			if tview.TaggedStringWidth(tview.Escape(string(runes))) > budget {
				for len(runes) > 0 && tview.TaggedStringWidth(tview.Escape(string(runes))+"…") > budget {
					runes = runes[:len(runes)-1]
				}
				text = tview.Escape(string(runes)) + "…"
				if a.messageColor != "" {
					text = "[" + a.messageColor + "]" + text + "[-]"
				}
			}
			hints = append([]string{text}, hints...)
		} else {
			hints = append(hints, text)
		}
	}
	if a.warning != "" {
		hints = append(hints, "[yellow]"+tview.Escape(jj.Clean(a.warning))+"[-]")
	}
	const help = "Help: [aqua]?[-]"
	if a.footerWidth > 0 {
		if tview.TaggedStringWidth(help) > a.footerWidth {
			return "[aqua]?[-]"
		}
		remaining := a.footerWidth - tview.TaggedStringWidth(help)
		gap := tview.TaggedStringWidth(separator)
		for i, hint := range hints {
			remaining -= tview.TaggedStringWidth(hint) + gap
			if remaining < 0 {
				hints = hints[:i]
				break
			}
		}
	}
	return strings.Join(append(hints, help), separator)
}
func (a *app) notice(s string) { a.statusNotice(s, "") }
func (a *app) warn(s string)   { a.statusNotice(s, "yellow") }

func (a *app) statusNotice(s, color string) {
	a.message, a.messageColor = s, color
	a.titles()
}
func (a *app) quit() {
	if a.working {
		a.confirmRows("Quit while a command is running?", "Cancel action and quit", func() {
			a.quitting = true
			a.cancelAction()
		}, item{title: "Completed changes are not undone. GUI editors may remain open."})
		return
	}
	a.quitting = true
	a.screen.Stop()
}
func (a *app) background(work func() func()) {
	a.backgroundNamed("Reading repository", work)
}

func (a *app) backgroundNamed(label string, work func() func()) {
	a.workLabel = label
	a.working = true
	a.titles()
	go func() {
		apply := work()
		a.screen.QueueUpdateDraw(func() {
			a.working = false
			cancelled := a.runner.Control.Cancelled()
			if cancelled {
				if a.modal != nil && (a.modal.title == "Force stop running action?" || a.modal.title == "Quit while a command is running?") {
					a.closeMenu()
				}
				a.runner.Control.Reset()
				a.busy = false
				a.loadingPreview = false
				a.afterRead = nil
				a.pendingLabel, a.pendingValid = "", nil
				a.requested = ""
				a.record(jj.Result{Label: "Cancelled running action", Err: jj.ErrCancelled})
			}
			if a.quitting {
				a.screen.Stop()
				return
			}
			if cancelled {
				a.refresh("Action cancelled; completed changes are preserved", "yellow")
				return
			}
			apply()
			a.runPendingAction()
			if !a.busy && !a.working {
				a.requestPreview()
			}
			if !a.busy && !a.working {
				a.workLabel = ""
			}
			a.titles()
		})
	}()
}
func (a *app) refresh(message, color string) {
	a.refreshThen(message, color, nil)
}

func (a *app) refreshThen(message, color string, next func()) {
	if a.deferAction("Refresh workspace", nil, func() { a.refreshThen(message, color, next) }) {
		return
	}
	a.busy = true
	a.distanceGeneration++
	a.titles()
	a.backgroundNamed("Refreshing workspace", func() func() {
		snapshot, results, err := a.runner.Snapshot(func(progress jj.Snapshot) {
			a.screen.QueueUpdateDraw(func() {
				a.snapshot.Diagnostics, a.snapshot.SnapshotFailed = progress.Diagnostics, progress.SnapshotFailed
				a.minimized[status] = false
				a.renderText(status)
				a.layout()
			})
		})
		return func() {
			a.busy = false
			clear(a.bookmarkDistances[:])
			a.upstreamDistances = nil
			clear(a.distanceRequested[:])
			a.record(results...)
			a.foldedAt, a.foldedCount, a.foldedChanges = "", 0, nil
			clear(a.revisionFiles[:])
			a.closeBookmarkHistory()
			a.reviewList = nil
			a.picking = nil
			a.commitFilter = nil
			a.layout()
			if a.modal == nil && a.input == nil {
				a.screen.SetFocus(a.view(a.focus))
			}
			if err != nil {
				if !snapshot.SnapshotFailed {
					snapshot.SnapshotFailed = true
					if snapshot.Diagnostics != "" {
						snapshot.Diagnostics += "\n"
					}
					snapshot.Diagnostics += err.Error()
				}
				a.minimized[status] = false
				a.snapshot = snapshot
				a.renderWorkspaces()
				clear(a.markedChanges)
				clear(a.workingFiles.partial)
				clear(a.workingFiles.marked)
				a.workingFiles.entries = a.snapshot.Files
				a.workingFiles.render()
				a.statusText = "Could not refresh workspace"
				a.renderText(status)
				a.renderRefs()
				a.renderChanges()
				if snapshot.Stale {
					a.statusText = "Workspace is stale\nPress Shift+U to update it.\nFiles are unavailable until the update succeeds."
					a.renderText(status)
					a.statusNotice("Workspace is stale; Shift+U to update", "yellow")
				} else {
					a.statusNotice("Refresh failed; see Status (1) or Command Log (5)", "red")
				}
				return
			}
			if a.snapshot.Working().ID != snapshot.Working().ID {
				clear(a.workingFiles.partial)
				clear(a.workingFiles.marked)
			}
			a.snapshot = snapshot
			a.renderWorkspaces()
			a.operationLog.key, a.evolutionLog.key = "", ""
			if len(a.markedChanges) != 0 {
				marks := make(map[string]bool)
				for _, c := range snapshot.Changes {
					if a.markedChanges[c.ID] {
						marks[c.ID] = true
					}
				}
				a.markedChanges = marks
			}
			a.workingFiles.entries = a.snapshot.Files
			a.workingFiles.render()
			a.statusText = workingSummary(snapshot)
			if a.remote != "" && !contains(snapshot.Remotes, a.remote) {
				a.remote = ""
			}
			a.renderText(status)
			a.renderRefs()
			a.renderChanges()
			a.requested = ""
			a.statusNotice(message, color)
			if next != nil {
				next()
			}
			a.loadBookmarkDistances()
		}
	})
}

func (a *app) loadBookmarkDistances() {
	tab := a.tab
	if tab >= len(a.bookmarkDistances) || a.busy || a.distanceRequested[tab] || a.quitting {
		return
	}
	id := a.snapshot.Working().ID
	if id == "" || len(a.snapshot.Bookmarks) == 0 {
		return
	}
	a.distanceRequested[tab] = true
	generation := a.distanceGeneration
	go func() {
		distances, result := a.runner.BookmarkDistances(id, tab == 1)
		results := []jj.Result{result}
		var upstream map[string][]jj.UpstreamDistance
		if tab == 0 {
			rows, result := a.runner.UpstreamDistances()
			results = append(results, result)
			upstream = make(map[string][]jj.UpstreamDistance)
			for _, row := range rows {
				upstream[row.Name] = append(upstream[row.Name], row)
			}
		}
		a.screen.QueueUpdateDraw(func() {
			if a.quitting || generation != a.distanceGeneration {
				return
			}
			a.record(results...)
			a.bookmarkDistances[tab] = distances
			if tab == 0 {
				a.upstreamDistances = upstream
			}
			if tab == a.tab && a.refHistory == nil {
				a.renderRefs()
			}
		})
	}()
}
func contains(items []string, s string) bool {
	for _, x := range items {
		if x == s {
			return true
		}
	}
	return false
}

func (a *app) deferAction(label string, valid func() bool, run func()) bool {
	if !a.busy && !a.working && !a.loadingPreview {
		return false
	}
	if a.busy {
		a.blockedMessage = "Not queued: " + label + "; retry after current operation"
		a.titles()
		return true
	}
	focus, scope, view := a.focus, a.bindingScope(), a.view(a.focus)
	root, generation := a.runner.Root, a.distanceGeneration
	working, source, history := a.snapshot.Working().ID, a.source, a.refHistory
	modal, input := a.modal, a.input
	selection := ""
	if list, ok := view.(*styledList); ok && list.GetItemCount() > 0 {
		selection = fmt.Sprintf("%d:%s", list.GetCurrentItem(), list.copyText())
	}
	previous := a.pendingLabel
	a.pendingLabel = label
	check := func() bool {
		if list, ok := view.(*styledList); ok && selection != "" && selection != fmt.Sprintf("%d:%s", list.GetCurrentItem(), list.copyText()) {
			return false
		}
		return !a.quitting && a.runner.Root == root && a.distanceGeneration == generation &&
			a.snapshot.Working().ID == working && a.source == source && a.refHistory == history &&
			a.focus == focus && a.bindingScope() == scope && a.view(focus) == view &&
			a.modal == modal && a.input == input && (valid == nil || valid())
	}
	a.pendingValid = check
	a.afterRead = func() {
		if check() {
			run()
		} else {
			a.blockedMessage = "Cancelled queued " + label + ": context changed"
		}
	}
	a.blockedMessage = ""
	if previous != "" && previous != label {
		a.blockedMessage = "Replaced queued " + previous
	}
	a.titles()
	return true
}

func (a *app) runPendingAction() {
	if a.afterRead == nil || a.busy || a.working {
		return
	}
	run := a.afterRead
	a.afterRead, a.pendingValid = nil, nil
	a.pendingLabel = ""
	a.blockedMessage = ""
	run()
}
