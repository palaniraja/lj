package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
	"lj/internal/jj"
)

type item struct {
	title, detail     string
	pick              func()
	markup, search    string
	heading, revision bool
	remote            string
}
type menu struct {
	title, query  string
	view          *styledList
	rows          []item
	shown         []item
	help, helpAll bool
	copyLines     bool
	manageRemotes bool
	overlayHeight int
	detailWidth   int
	prev          *menu
	targetPick    func(jj.Change)
	targetFirst   string
}

func (a *app) openMenu(title string, rows []item) {
	a.openMenuAt(title, rows, 0)
}

func (a *app) openOverlayMenu(title string, rows []item) {
	height := min(len(rows)+2, 12)
	if a.height > 0 {
		height = min(height, max(3, a.height-2))
	}
	a.openMenuAt(title, rows, height)
}

func (a *app) openMenuAt(title string, rows []item, overlayHeight int) {
	details := slices.ContainsFunc(rows, func(row item) bool { return row.detail != "" })
	m := &menu{title: title, rows: rows, view: listView(details), overlayHeight: overlayHeight}
	a.modal = m
	a.showMenu()
}
func centeredOverlay(view tview.Primitive, height, weight int, measure ...func(int) int) *tview.Flex {
	row := tview.NewFlex().AddItem(nil, 0, 1, false).AddItem(view, 0, 5, true).AddItem(nil, 0, 1, false)
	box := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(nil, 0, 1, false).AddItem(row, height, weight, true).AddItem(nil, 0, 1, false)
	box.SetDrawFunc(func(_ tcell.Screen, x, y, width, available int) (int, int, int, int) {
		contentWidth := max(1, (width-width/7)*5/6-2)
		wanted := height
		if len(measure) > 0 {
			wanted = measure[0](contentWidth)
		}
		if form, ok := view.(*tview.Flex); ok && form.GetItemCount() > 0 {
			if metadata, ok := form.GetItem(0).(*tview.TextView); ok {
				text := metadata.GetText(false)
				wanted += len(tview.WordWrap(text, contentWidth)) - strings.Count(text, "\n") - 1
			}
		}
		if height > 0 {
			box.ResizeItem(row, min(max(3, wanted), max(1, available)), weight)
		}
		return x, y, width, available
	})
	return box
}

func (a *app) showMenu() {
	a.rangeList = nil
	m := a.modal
	m.view.SetSelectedFunc(func(i int, _ string, _ string, _ rune) {
		label, _ := m.view.GetItemText(i)
		if m.targetPick != nil && label == loadMoreHistoryLabel {
			a.loadMoreHistory()
			return
		}
		if i >= 0 && i < len(m.shown) && m.shown[i].pick != nil {
			pick := m.shown[i].pick
			a.closeMenu()
			pick()
		}
	})
	var body tview.Primitive = m.view
	if m.overlayHeight > 0 {
		body = centeredOverlay(m.view, m.overlayHeight, 0, func(width int) int {
			if m.detailWidth != width {
				m.detailWidth = width
				a.renderMenu()
			}
			lines := m.view.GetItemCount()
			if m.view.secondary {
				lines *= 2
			}
			return lines + 2
		})
	} else if m.help {
		body = centeredOverlay(m.view, 0, 4)
	} else {
		m.view.SetDrawFunc(func(_ tcell.Screen, x, y, width, height int) (int, int, int, int) {
			if m.detailWidth != max(1, width-2) {
				m.detailWidth = max(1, width-2)
				a.renderMenu()
			}
			return x + 1, y + 1, max(0, width-2), max(0, height-2)
		})
	}
	a.pages.RemovePage("menu").AddPage("menu", body, true, true)
	a.screen.SetFocus(m.view)
	a.renderMenu()
}
func (a *app) renderMenu() {
	m := a.modal
	selected := m.view.GetCurrentItem()
	if m.query != "" && m.view.search == nil {
		m.view.rememberSelection()
	}
	rows := m.rows
	if !m.help && m.detailWidth > 0 {
		rows = wrapMenuMessages(rows, m.detailWidth)
	}
	m.shown = fillMenuList(m.view, rows, m.query, m.help)
	query := m.query
	if m.help {
		query = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(query, "key:"), "@"))
	}
	m.view.setSearch(query)
	if m.targetPick != nil && historyHasMore(a.snapshot.Changes, a.runner.HistoryLimit) {
		m.view.AddItem(loadMoreHistoryLabel, "", 0, nil)
	}
	m.view.SetCurrentItem(selected)
	if m.query == "" {
		m.view.restoreSelection()
	}
	a.titles()
}

func wrapMenuMessages(rows []item, width int) []item {
	if slices.ContainsFunc(rows, func(r item) bool { return r.pick != nil }) {
		width -= 2
	}
	width = max(1, width)
	var wrapped []item
	for _, row := range rows {
		if row.pick != nil {
			wrapped = append(wrapped, row)
			continue
		}
		text := row.markup
		if text == "" {
			text = tview.Escape(jj.Clean(row.title))
		}
		if !strings.ContainsAny(text, "\n\r") && tview.TaggedStringWidth(text) <= width {
			wrapped = append(wrapped, row)
			continue
		}
		lines := tview.WordWrap(text, width)
		if len(lines) == 0 {
			lines = []string{""}
		}
		for _, line := range lines {
			part := row
			part.markup = line
			wrapped = append(wrapped, part)
		}
	}
	return wrapped
}

func helpMatch(r item, query string) bool {
	key, _, hasKey := strings.Cut(r.title, "  ")
	for _, prefix := range []string{"@", "key:"} {
		if q, ok := strings.CutPrefix(query, prefix); ok {
			q = strings.TrimSpace(q)
			return hasKey && (q == "" || matchHelpKey(key, q))
		}
	}
	if len([]rune(query)) == 1 {
		return hasKey && key == query
	}
	return literal(r.title+" "+r.detail, query) || hasKey && matchHelpKey(key, query)
}

func matchHelpKey(key, query string) bool {
	if len([]rune(query)) == 1 {
		return key == query
	}
	return strings.EqualFold(key, query)
}

func fillMenuList(view *styledList, rows []item, query string, help bool) []item {
	view.Clear()
	mixed := !help && slices.ContainsFunc(rows, func(r item) bool { return r.pick != nil }) &&
		slices.ContainsFunc(rows, func(r item) bool { return r.pick == nil })
	var shown []item
	for _, r := range rows {
		if help && !r.heading && !helpMatch(r, query) || !help && !literal(r.title+" "+r.detail+" "+r.search, query) {
			continue
		}
		shown = append(shown, r)
		title := r.markup
		if title == "" {
			title = tview.Escape(jj.Clean(r.title))
		}
		if help && r.heading && r.title == "" {
			title = ""
		} else if help && r.heading {
			title = strings.Repeat(" ", 15) + "[green::b]── " + tview.Escape(jj.Clean(r.title)) + " ──[-::-]"
		} else if help {
			key, action, _ := strings.Cut(jj.Clean(r.title), "  ")
			if r.detail != "" && r.detail != "Global" {
				action += " (" + r.detail + ")"
			}
			title = fmt.Sprintf("[aqua]%s[-]  %s", tview.Escape(fmt.Sprintf("%16s", key)), tview.Escape(action))
		} else if mixed {
			if r.pick != nil {
				title = "[aqua]›[-] " + title
			} else if r.revision {
				title = "  " + title
			} else if title != "" {
				title = "  [::d]" + title + "[::-]"
			}
		}
		view.AddItem(title, tview.Escape(jj.Clean(r.detail)), 0, nil)
	}
	if len(shown) == 0 {
		view.AddItem("No matches", "", 0, nil)
	}
	return shown
}

func (m *menu) style(active bool) {
	stylePanel(m.view, m.heading(), active, m.query != "")
}

func (m *menu) heading() string {
	title := m.title + " · / Search · Esc Back"
	if m.copyLines {
		title = m.title + " · v / Shift+↑/↓ Select · y Copy · / Search · Esc Clear/Back"
	}
	if m.overlayHeight > 0 && m.copyLines {
		title = m.title + " · Esc Back · y Copy · / Search"
	} else if m.overlayHeight > 0 {
		title = m.title + " · Enter Select · Esc Cancel"
	} else if m.help {
		title = m.title + " · Enter Run · / Search · @ Key Search · Esc Back"
	}
	if m.query != "" {
		title += fmt.Sprintf(" · %d matches: %s", len(m.shown), m.query)
	}
	return title
}
func (a *app) closeMenu() {
	prev := a.modal.prev
	a.modal = prev
	a.pages.RemovePage("menu")
	if prev != nil {
		a.showMenu()
	} else {
		a.screen.SetFocus(a.view(a.focus))
		a.titles()
	}
}
func (a *app) confirm(title, details string, yes func()) {
	a.confirmRows(title, "Confirm", yes, item{title: details})
}

func revisionDetail(label string, c jj.Change) item {
	return revisionRow(label, c, strings.TrimLeft(changeLabel(c), " "))
}

func revisionRow(label string, c jj.Change, markup string) item {
	return item{
		title:    label + " " + shortChange(c),
		markup:   tview.Escape(jj.Clean(label)) + " " + markup,
		search:   c.ID + " " + c.Change,
		revision: true,
	}
}

func (a *app) confirmRows(title, action string, yes func(), details ...item) {
	rows := []item{{title: "Cancel", pick: func() {}}, {title: action, pick: yes}}
	a.openMenuAt(title, append(rows, details...), len(rows)+len(details)+2)
}
func (a *app) prompt(title, label, value string, done func(string)) {
	a.openInput(title, label, value, done)
}

func (a *app) openInput(title, label, value string, done func(string), metadata ...string) {
	searching := title == ""
	field := tview.NewInputField().SetLabel(label + ": ").SetText(value).
		SetLabelColor(uiColors["metadata"]).SetFieldTextColor(tcell.ColorDefault).
		SetFieldBackgroundColor(tcell.ColorDefault)
	field.SetBackgroundColor(tcell.ColorDefault)
	const controls = "Enter Apply · Esc Cancel"
	var box *tview.Flex
	if searching {
		stylePanel(field, controls, true, true)
		box = tview.NewFlex().SetDirection(tview.FlexRow).AddItem(nil, 0, 1, false).AddItem(field, 3, 0, true)
	} else if len(metadata) > 0 {
		field.SetLabel("")
		details := strings.Join(metadata, "\n") + "\n\n" + tview.Escape(label) + ":"
		box = centeredOverlay(inputForm(title+" · "+controls, details, field), strings.Count(details, "\n")+5, 0)
	} else {
		stylePanel(field, title+" · "+controls, true, false)
		field.SetPlaceholder("Type here").SetPlaceholderTextColor(uiColors["metadata"])
		box = centeredOverlay(field, 3, 0)
	}
	a.showInput(box, field)
	field.SetDoneFunc(func(k tcell.Key) {
		a.closeInput()
		if k == tcell.KeyEnter {
			done(field.GetText())
		}
	})
}
func fuzzyContains(value, query string) bool {
	runes := []rune(strings.ToLower(query))
	i := 0
	for _, r := range strings.ToLower(value) {
		if i < len(runes) && r == runes[i] {
			i++
		}
	}
	return i == len(runes)
}

func (a *app) suggestedInput(title, value string, candidates []string, done func(string)) {
	if len(candidates) == 0 {
		a.openInput(title, "Search text", value, done, "Enter text to search for.")
		return
	}
	field := tview.NewInputField().SetText(value).SetFieldTextColor(tcell.ColorDefault).SetFieldBackgroundColor(tcell.ColorDefault)
	stylePanel(field, title+" · Enter Apply · Tab Suggestions", true, true)
	list := listView(false)
	stylePanel(list, "Suggestions · Tab Edit · Esc Cancel", false, false)
	list.SetSelectedStyle(selectionStyle(true))
	form := tview.NewFlex().SetDirection(tview.FlexRow).AddItem(field, 3, 0, true).AddItem(list, 0, 1, false)
	var shown []string
	overlay := centeredOverlay(form, 8, 0, func(int) int {
		return min(5, max(3, len(shown))) + 5
	})
	update := func(query string) {
		list.Clear()
		shown = shown[:0]
		for _, candidate := range candidates {
			if fuzzyContains(candidate, query) {
				shown = append(shown, candidate)
				list.AddItem(tview.Escape(jj.Clean(candidate)), "", 0, nil)
			}
		}
		if len(shown) == 0 {
			list.AddItem("No suggestions", "", 0, nil)
		}
	}
	apply := func(value string) { a.closeInput(); done(value) }
	field.SetChangedFunc(update)
	field.SetDoneFunc(func(key tcell.Key) {
		switch key {
		case tcell.KeyTab:
			if len(shown) != 0 {
				a.screen.SetFocus(list)
			}
		case tcell.KeyEnter:
			value := field.GetText()
			switch {
			case strings.TrimSpace(value) == "":
				if len(shown) != 0 {
					a.screen.SetFocus(list)
				}
			case slices.Contains(shown, value) || len(shown) == 0:
				apply(value)
			case len(shown) == 1:
				apply(shown[0])
			default:
				a.screen.SetFocus(list)
			}
		case tcell.KeyEsc:
			a.closeInput()
		}
	})
	list.SetSelectedFunc(func(i int, _, _ string, _ rune) {
		if i >= 0 && i < len(shown) {
			apply(shown[i])
		}
	})
	list.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		switch e.Key() {
		case tcell.KeyTab, tcell.KeyBacktab:
			a.screen.SetFocus(field)
		case tcell.KeyEsc:
			a.closeInput()
		default:
			return e
		}
		return nil
	})
	update(value)
	a.showInput(overlay, field)
}

func inputForm(title, details string, field tview.Primitive) *tview.Flex {
	metadata := tview.NewTextView().SetDynamicColors(true).SetWrap(true).SetWordWrap(true).SetText(details).SetTextColor(uiColors["metadata"])
	metadata.SetBackgroundColor(tcell.ColorDefault)
	form := tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(metadata, strings.Count(details, "\n")+1, 0, false).AddItem(field, 0, 1, true)
	form.SetDrawFunc(func(_ tcell.Screen, x, y, width, height int) (int, int, int, int) {
		lines := len(tview.WordWrap(details, max(1, width-2)))
		form.ResizeItem(metadata, min(max(1, lines), max(1, height-3)), 0)
		return x + 1, y + 1, max(0, width-2), max(0, height-2)
	})
	stylePanel(form, title, true, true)
	form.SetBackgroundColor(tcell.ColorDefault)
	return form
}

func (a *app) descriptionInput(action, details, value string, done func(string)) {
	field := tview.NewTextArea().SetTextStyle(tcell.StyleDefault).SetText(value, false)
	if value != "" {
		field.SetSelectedStyle(tcell.StyleDefault.Reverse(true))
		field.Select(0, field.GetTextLength())
	}
	field.SetBackgroundColor(tcell.ColorDefault)
	form := inputForm("Enter "+action+" · Meta+Enter Newline · Esc Cancel", details+"\n\nDescription:", field)
	field.SetInputCapture(func(e *tcell.EventKey) *tcell.EventKey {
		switch e.Key() {
		case tcell.KeyEsc:
			a.closeInput()
		case tcell.KeyEnter:
			if e.Modifiers()&(tcell.ModAlt|tcell.ModMeta) != 0 {
				return tcell.NewEventKey(tcell.KeyEnter, 0, tcell.ModNone)
			}
			if e.Modifiers() != tcell.ModNone {
				return nil
			}
			a.closeInput()
			done(field.GetText())
		default:
			return e
		}
		return nil
	})
	a.showInput(centeredOverlay(form, 9, 0), field)
}

func (a *app) showInput(body, field tview.Primitive) {
	a.rangeList = nil
	a.input = field
	a.pages.AddPage("input", body, true, true)
	a.screen.SetFocus(field)
	a.titles()
}

func (a *app) closeInput() {
	a.pages.RemovePage("input")
	a.input = nil
	if a.modal != nil {
		a.screen.SetFocus(a.modal.view)
	} else {
		a.screen.SetFocus(a.view(a.focus))
	}
	a.titles()
}

type nativeLog struct {
	active            bool
	view              *tview.TextView
	text, query, key  string
	list              *styledList
	operations, shown []jj.Operation
	head              string
}

func (a *app) nativeLog(p pane) *nativeLog {
	var log *nativeLog
	switch p {
	case changes:
		log = &a.operationLog
	case history:
		log = &a.evolutionLog
	}
	if log == nil || !log.active {
		return nil
	}
	if log.view == nil {
		log.view = textView().SetDynamicColors(true)
	}
	if p == changes && log.list == nil {
		log.list = listView(false)
	}
	return log
}

func (a *app) renderOperations() {
	log := &a.operationLog
	selected := ""
	if i := log.list.GetCurrentItem(); i >= 0 && i < len(log.shown) {
		selected = log.shown[i].ID
	}
	log.list.Clear()
	log.shown = nil
	var current jj.Operation
	for _, op := range log.operations {
		if op.Current {
			current = op
		}
	}
	for _, op := range log.operations {
		label := ansiMarkup(op.Label)
		if op.User != current.User {
			label += " [gray]" + tview.Escape(jj.Clean(op.User)) + "[-]"
		}
		if op.Workspace != current.Workspace {
			label += " [gray]" + tview.Escape(jj.Clean(op.Workspace)) + "[-]"
		}
		if !literal(jj.Clean(op.Label)+" "+op.User+" "+op.Workspace, log.query) {
			continue
		}
		prefix := "  "
		if op.Current {
			prefix = "@ "
		}
		log.list.AddItem(prefix+label, "", 0, nil)
		log.shown = append(log.shown, op)
		if op.ID == selected {
			log.list.SetCurrentItem(len(log.shown) - 1)
		}
	}
	if len(log.shown) == 0 {
		text := "No matching operations"
		if len(log.operations) == 0 {
			text = log.text
		}
		log.list.AddItem(text, "", 0, nil)
	}
}

func (a *app) switchHistoryTab() {
	log := &a.operationLog
	if a.focus == history {
		log = &a.evolutionLog
	}
	log.active = !log.active
	a.setFocus(a.focus)
}

func (a *app) loadNativeLogs() {
	if a.busy || a.working || a.quitting {
		return
	}
	for _, p := range []pane{changes, history} {
		log := a.nativeLog(p)
		if log == nil {
			continue
		}
		id := "operations"
		if p == history {
			revision := a.selectedRevision()
			if revision.ID == "" {
				revision = a.snapshot.Working()
			}
			id = revision.ID
			if id == "" {
				log.key = ""
				log.text = "No revision selected"
				a.renderText(p)
				continue
			}
		}
		if log.key == id {
			continue
		}
		log.key = id
		if p == changes {
			log.operations, log.shown, log.head = nil, nil, ""
		}
		log.text = "Loading history…"
		a.renderText(p)
		generation := a.distanceGeneration
		a.background(func() func() {
			var result jj.Result
			if p == changes {
				result = a.runner.OperationLog()
			} else {
				result = a.runner.EvolutionLog(id)
			}
			return func() {
				a.record(result)
				if generation != a.distanceGeneration || log.key != id {
					return
				}
				log.text = ansiMarkup(result.Stdout)
				if p == changes && result.Err == nil {
					rows, err := jj.DecodeOperations(result)
					if err != nil {
						result.Err = err
						result.Stderr = "Could not decode operation log"
					} else {
						log.operations = rows
						for _, op := range rows {
							if op.Current {
								log.head = op.ID
							}
						}
					}
				}
				if result.Err != nil {
					log.text = tview.Escape(jj.Clean(result.Stderr))
					if log.text == "" {
						log.text = "Could not load history; refresh to retry"
					}
				}
				if a.nativeLog(p) == log {
					a.renderText(p)
				}
			}
		})
		return
	}
}

type commitFilter struct {
	kind, value  string
	ref          jj.Ref
	entries      []jj.Change
	historyLimit int
	restore      func()
}

func (a *app) historyFilter(p pane) *commitFilter {
	if p == bookmarks && a.refHistory != nil {
		return a.refHistory.filter
	}
	if p == changes {
		return a.commitFilter
	}
	return nil
}

func (a *app) historyEntries(p pane) []jj.Change {
	if filter := a.historyFilter(p); filter != nil {
		return filter.entries
	}
	if p == bookmarks {
		return a.refHistory.entries
	}
	return a.snapshot.Changes
}

func (a *app) setCommitFilter(p pane, filter *commitFilter) {
	if prev := a.historyFilter(p); prev != nil && prev.restore != nil {
		if filter == nil {
			prev.restore()
			return
		}
		if filter.restore == nil {
			filter.restore = prev.restore
		}
	}
	if p == bookmarks {
		a.refHistory.filter = filter
		a.refHistory.query = ""
		clear(a.refHistory.marked)
		a.renderBookmarkHistory()
	} else {
		a.commitFilter = filter
		a.filters[changes] = ""
		clear(a.markedChanges)
		a.renderChanges()
	}
	a.requested = ""
	a.message, a.messageColor = "", ""
	a.setFocus(p)
}

func (a *app) openCommitFilter() {
	p := a.focus
	if p == bookmarks && a.refHistory == nil && !a.workingCopyRow() {
		r := a.ref()
		if !a.removeWarning(r.Target != "" && !r.Conflict, "Select an unconflicted reference") {
			return
		}
	}
	rows := []item{
		{title: "Enter path to filter by", pick: func() { a.pickCommitFilter(p, "Path") }},
		{title: "Enter author to filter by", pick: func() { a.pickCommitFilter(p, "Author") }},
		{title: "Commit Contains", pick: func() { a.pickCommitFilter(p, "Commit Contains") }},
		{title: "Commit Contains Changes", pick: func() { a.pickCommitFilter(p, "Commit Contains Changes") }},
	}
	if a.historyFilter(p) != nil {
		rows = append(rows, item{title: "Clear filter", pick: func() { a.setCommitFilter(p, nil) }})
	}
	rows = append(rows, item{title: "Cancel", pick: func() {}})
	a.openOverlayMenu("Filter commits", rows)
}

func (a *app) applyCommitFilter(destination pane, filter *commitFilter, valid func() bool) {
	if filter.value == "" || !valid() {
		return
	}
	if a.deferAction("Filter history", valid, func() { a.applyCommitFilter(destination, filter, valid) }) {
		return
	}
	origin := a.focus
	a.background(func() func() {
		result := a.runner.FilterHistory(filter.ref.Target, filter.kind, filter.value)
		entries, err := jj.DecodeHistory(result)
		return func() {
			a.record(result)
			if !valid() || a.modal != nil || a.input != nil {
				return
			}
			if err != nil {
				a.statusNotice("Could not filter commits; see Command log", "red")
				return
			}
			filter.entries, filter.historyLimit = entries, a.runner.HistoryLimit
			if filter.kind == "File" {
				filter.restore = a.suspendFileView(origin, destination)
			} else if destination != origin {
				a.revisionFiles[destination] = nil
			}
			a.setCommitFilter(destination, filter)
		}
	})
}

func restoreHistoryRow(list *styledList, shown []jj.Change, selected string, row int) {
	if selected == "" && len(shown) > 0 {
		list.SetCurrentItem(min(row, len(shown)-1))
	}
	for row, c := range shown {
		if c.ID == selected {
			list.SetCurrentItem(row)
			break
		}
	}
}

func (a *app) pickCommitFilter(p pane, kind string) {
	h, view := a.refHistory, a.view(p)
	var ref jj.Ref
	destination, entries := p, a.snapshot.Changes
	switch p {
	case files:
		destination = changes
	case bookmarks:
		if h != nil {
			ref, entries = h.ref, h.entries
		} else {
			destination, ref = changes, a.ref()
			if a.workingCopyRow() {
				ref = jj.Ref{Name: "@", Target: a.snapshot.Working().ID}
			}
		}
	case changes:
		if f := a.commitFilter; f != nil {
			ref = f.ref
		}
	}
	value := ""
	if f := a.historyFilter(p); f != nil && f.kind == kind {
		value = f.value
	}
	stillHere := func() bool {
		if a.focus != p || a.view(p) != view || p == bookmarks && h != a.refHistory {
			return false
		}
		if p != bookmarks || h != nil {
			return true
		}
		if ref.Name == "@" && ref.Remote == "" && a.workingCopyRow() {
			return a.snapshot.Working().ID == ref.Target
		}
		return a.ref() == ref
	}
	apply := func(value string) {
		a.applyCommitFilter(destination, &commitFilter{kind: kind, value: strings.TrimSpace(value), ref: ref}, stillHere)
	}
	show := func(paths []jj.File) {
		if !stillHere() || a.modal != nil || a.input != nil {
			return
		}
		a.suggestedInput("Filter by "+kind, value, commitFilterSuggestions(kind, entries, paths), apply)
	}
	if kind != "Path" {
		show(nil)
		return
	}
	if a.busy {
		show(a.snapshot.Files)
		return
	}
	if a.deferAction("Load filter paths", stillHere, func() { a.pickCommitFilter(p, kind) }) {
		return
	}
	treeID := ref.Target
	if treeID == "" {
		treeID = a.snapshot.Working().ID
	}
	a.background(func() func() {
		result := a.runner.TreeFiles(treeID)
		paths, _ := jj.DecodeFiles(result)
		return func() {
			a.record(result)
			show(append(paths, a.snapshot.Files...))
		}
	})
}

func commitFilterSuggestions(kind string, entries []jj.Change, paths []jj.File) []string {
	var choices []string
	if kind == "Path" {
		for _, f := range paths {
			for _, name := range f.Paths() {
				choices = append(choices, name)
				choices = append(choices, ancestorDirs(name)...)
			}
		}
	} else if kind == "Author" || kind == "Commit Contains" {
		for _, c := range entries {
			if kind == "Commit Contains" {
				choices = append(choices, c.Description)
				choices = append(choices, c.Bookmarks...)
			}
			choices = append(choices, c.Author, c.Email)
		}
	}
	slices.Sort(choices)
	return slices.DeleteFunc(slices.Compact(choices), func(s string) bool { return s == "" })
}

func (a *app) searchHelp(value string) {
	a.openInput("", "Help search (@ for keys)", value, func(q string) {
		a.modal.query = strings.TrimSpace(q)
		a.fillHelp()
	})
}

func (a *app) search() {
	if m := a.modal; m != nil {
		if m.help {
			a.searchHelp(m.query)
			return
		}
		a.openInput("", "Filter", m.query, func(q string) { m.query = q; a.renderMenu() })
		return
	}
	p := a.focus
	view := a.view(p)
	a.openInput("", "Search", a.filter(p), func(q string) {
		if a.view(p) == view {
			a.setFilter(p, q)
		}
	})
}
func (a *app) filter(p pane) string {
	if p == files && a.workspacesActive {
		return a.workspaceQuery
	}
	if log := a.nativeLog(p); log != nil {
		return log.query
	}
	if b := a.browser(p); b != nil {
		return b.query
	}
	if p == bookmarks && a.refHistory != nil {
		return a.refHistory.query
	}
	return a.filters[p]
}

func (a *app) setFilter(p pane, q string) {
	previous := a.filter(p)
	view := a.view(p)
	if previous == "" && q != "" {
		switch v := view.(type) {
		case *styledList:
			v.rememberSelection()
		case *tview.TextView:
			cursor, _ := a.textCursor(v)
			a.searchOrigin[p] = *cursor
			_, a.searchOrigin[p].column = v.GetScrollOffset()
		}
	}
	log, b := a.nativeLog(p), a.browser(p)
	switch {
	case p == files && a.workspacesActive:
		a.workspaceQuery = q
		a.renderWorkspaces()
	case log != nil:
		log.query = q
		a.textMatch[p] = 0
		a.renderText(p)
	case b != nil:
		b.query = q
		b.render()
		a.notice(fmt.Sprintf("%d visible rows", len(b.rows)))
	case p == bookmarks && a.refHistory != nil:
		a.refHistory.query = q
		a.renderBookmarkHistory()
		a.notice(fmt.Sprintf("%d matching changes", len(a.refHistory.shown)))
	default:
		a.filters[p] = q
		a.textMatch[p] = 0
		switch p {
		case bookmarks:
			a.renderRefs()
			a.notice(fmt.Sprintf("%d matching refs", len(a.refsShown)))
		case changes:
			a.renderChanges()
			a.notice(fmt.Sprintf("%d matching changes", len(a.changesShown)))
		case history:
			a.renderHistory()
		default:
			a.renderText(p)
		}
	}
	if previous != "" && q == "" {
		switch v := view.(type) {
		case *styledList:
			v.restoreSelection()
		case *tview.TextView:
			a.message, a.messageColor = "", ""
			origin := a.searchOrigin[p]
			a.searchOrigin[p] = textSelection{}
			if origin.view == v && origin.text == v.GetText(true) {
				v.ScrollTo(origin.offset, origin.column)
				a.textSelection[p] = origin
			}
		}
	}
	a.titles()
	if p != preview && p == a.source && log == nil {
		a.requestPreview()
	}
}

type logEntry struct {
	short, details   string
	statusLength     int
	failed, internal bool
}

func (a *app) record(results ...jj.Result) {
	for _, r := range results {
		command := a.runner.Redact(jj.Shell(r.Args))
		short := command
		details := "Exact argv (redacted): " + command
		if r.Label == "" {
			tidy := []string{"jj"}
			i := 1
			for i < len(r.Args) && (r.Args[i] == "--no-pager" || strings.HasPrefix(r.Args[i], "--color=") || r.Args[i] == "--ignore-working-copy") {
				i++
			}
			tidy = append(tidy, r.Args[i:]...)
			short = a.runner.Redact(jj.Shell(tidy))
			text := strings.TrimSpace(r.Stdout + "\n" + r.Stderr)
			if len(tidy) > 1 && tidy[1] == "absorb" && r.Err == nil && nothingChanged(text) {
				text += "\n" + absorbHint
			}
			if text != "" {
				details += "\n\n" + clip(a.runner.Redact(text), 8000)
			}
		} else if len(r.Args) == 0 {
			short = a.runner.Redact(r.Label)
			details = ""
		}
		outcome := r.Outcome()
		if r.Duration > 0 {
			duration := r.Duration.Round(time.Millisecond).String()
			outcome += " " + duration
			details += "\nElapsed: " + duration
		}
		a.entries = append(a.entries, logEntry{short: outcome + "  " + short, details: details, statusLength: len(outcome), failed: r.Err != nil, internal: r.Internal && r.Err == nil})
	}
	if len(a.entries) > 200 {
		a.entries = append([]logEntry(nil), a.entries[len(a.entries)-200:]...)
	}
	if a.journal != nil && (a.focus == history || a.showReads || slices.ContainsFunc(results, func(r jj.Result) bool { return !r.Internal || r.Err != nil })) {
		a.renderHistory()
	}
}
func (a *app) renderHistory() {
	a.journal.Clear()
	q := a.filters[history]
	width := a.journalWidth
	if width < 2 {
		width = 80
	}
	commandColor := "[-]"
	for i := len(a.entries) - 1; i >= 0; i-- {
		e := a.entries[i]
		if e.internal && !a.showReads || !literal(e.short+" "+e.details, q) {
			continue
		}
		color := "green"
		if e.failed {
			color = "red"
		}
		open := func() { a.output(e.short, e.details) }
		remaining := e.statusLength
		for _, line := range tview.WordWrap(tview.Escape(e.short), width) {
			n := min(remaining, len(line))
			remaining -= n
			line = strings.TrimRight(line, " ")
			if n = min(n, len(line)); n > 0 {
				line = "[" + color + "]" + line[:n] + commandColor + line[n:]
			} else if commandColor != "[-]" {
				line = commandColor + line
			}
			a.journal.AddItem(line, "", 0, open)
		}
		if commandColor == "[-]" {
			commandColor = "[aqua]"
		} else {
			commandColor = "[-]"
		}
	}
	if a.journal.GetItemCount() == 0 {
		a.journal.AddItem("No matching entries; i toggles internal reads", "", 0, nil)
	}
}
func (a *app) output(title, body string) {
	a.openMenu(clip(title, 70), outputRows(body))
	a.modal.copyLines = true
	a.titles()
}

const absorbHint = "No marked edits could be assigned to a mutable commit. The original lines may be immutable or have more than one possible owner. Your edits remain in @."

func nothingChanged(text string) bool {
	text = strings.TrimSuffix(strings.TrimSpace(jj.Clean(text)), ".")
	return text == "Nothing changed" || strings.HasSuffix(text, "\nNothing changed")
}

func (a *app) resultPopup(label, body string) {
	a.openOverlayMenu(label, outputRows(body))
	a.modal.copyLines = true
	a.titles()
}

func outputRows(body string) []item {
	if strings.TrimSpace(jj.Clean(body)) == "" {
		body = "No captured output"
	}
	var rows []item
	for _, line := range strings.Split(body, "\n") {
		rows = append(rows, item{title: jj.Clean(line), markup: ansiMarkup(line)})
	}
	return rows
}

func (a *app) loadMoreHistory() {
	p := a.focus
	picker := a.modal
	if picker != nil && picker.targetPick == nil {
		return
	}
	scope := a.bindingScope()
	if picker != nil {
		p = changes
	}
	if picker == nil && scope != changes && scope != bookmarkHistory {
		return
	}
	h, filter := a.refHistory, a.historyFilter(p)
	view := a.view(p)
	if picker != nil {
		filter, view = nil, picker.view
	}
	root, working := a.runner.Root, a.snapshot.Working().ID
	stillHere := func() bool {
		if picker != nil {
			return a.modal == picker && a.input == nil && a.runner.Root == root && a.snapshot.Working().ID == working
		}
		return a.focus == p && a.view(p) == view && a.historyFilter(p) == filter &&
			a.runner.Root == root && a.snapshot.Working().ID == working &&
			(p != bookmarks || a.refHistory == h) && a.modal == nil && a.input == nil
	}
	if a.deferAction("Load more history", stillHere, a.loadMoreHistory) {
		return
	}
	batch := a.historyBatch
	if batch <= 0 {
		batch = a.runner.HistoryLimit
		if batch <= 0 {
			batch = jj.DefaultHistoryLimit
		}
	}
	before := len(a.historyEntries(p))
	if picker != nil {
		before = len(a.snapshot.Changes)
	}
	runner := a.runner
	runner.HistoryLimit = before + batch
	a.background(func() func() {
		var result jj.Result
		switch {
		case filter != nil:
			result = runner.FilterHistory(filter.ref.Target, filter.kind, filter.value)
		case p == bookmarks:
			result = runner.RefHistory(h.ref.Target)
		default:
			result = runner.RepositoryHistory()
		}
		entries, err := jj.DecodeHistory(result)
		return func() {
			a.record(result)
			if !stillHere() {
				return
			}
			if err != nil {
				a.statusNotice("Could not load more history; see Command Log", "red")
				return
			}
			list := view.(*styledList)
			selected := a.changeInPane(p).ID
			row := list.GetCurrentItem()
			offset, horizontal := list.GetOffset()
			switch {
			case filter != nil:
				filter.entries = entries
				filter.historyLimit = runner.HistoryLimit
			case p == bookmarks:
				h.entries = entries
				h.historyLimit = runner.HistoryLimit
			default:
				if wc := a.snapshot.Working(); wc.ID != "" && !slices.ContainsFunc(entries, func(c jj.Change) bool { return c.ID == wc.ID }) {
					entries = append([]jj.Change{wc}, entries[:min(len(entries), runner.HistoryLimit-1)]...)
				}
				a.snapshot.Changes = entries
				a.runner.HistoryLimit = runner.HistoryLimit
				a.foldedAt, a.foldedCount, a.foldedChanges = "", 0, nil
			}
			if picker != nil {
				a.renderChanges()
				picker.rows = a.targetRows(picker.targetFirst, picker.targetPick)
				a.renderMenu()
				list.SetCurrentItem(min(row, max(0, len(picker.shown)-1)))
			} else if p == bookmarks {
				a.renderBookmarkHistory()
			} else {
				a.renderChanges()
			}
			shown := a.changesShown
			if p == bookmarks {
				shown = h.shown
			}
			if picker != nil {
				shown = nil
			}
			restoreHistoryRow(list, shown, selected, row)
			list.SetOffset(offset, horizontal)
			added := max(0, len(entries)-before)
			if added == 0 {
				a.notice("No more matching revisions")
			} else {
				a.notice(fmt.Sprintf("Loaded %d more revisions (%d total)", added, len(entries)))
			}
		}
	})
}

func (a *app) canLoadMoreHistory(p pane) bool {
	limit := a.runner.HistoryLimit
	if filter := a.historyFilter(p); filter != nil {
		limit = filter.historyLimit
	} else if p == bookmarks && a.refHistory != nil {
		limit = a.refHistory.historyLimit
	}
	return historyHasMore(a.historyEntries(p), limit)
}

func historyHasMore(entries []jj.Change, limit int) bool {
	if limit <= 0 {
		limit = jj.DefaultHistoryLimit
	}
	return len(entries) >= limit
}
