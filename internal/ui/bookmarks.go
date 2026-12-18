package ui

import (
	"errors"
	"slices"
	"strings"
	"time"

	"lj/internal/config"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"

	"lj/internal/jj"
)

func (a *app) chooseRemote(title string, includeAll bool, pick func(string)) {
	var items []item
	if includeAll {
		items = append(items, item{title: "All remotes", pick: func() { pick("") }})
	}
	remotes := slices.Clone(a.snapshot.Remotes)
	slices.Sort(remotes)
	for _, remote := range remotes {
		items = append(items, item{title: remote, remote: remote, pick: func() { pick(remote) }})
	}
	if len(items) == 0 {
		a.warn("No configured Git remotes")
		return
	}
	a.openOverlayMenu(title, items)
}
func (a *app) filterRemote() {
	if !a.removeWarning(a.tab == 1, "Switch to the Remote tab first") {
		return
	}
	a.chooseRemote("All remotes · n Add · e Edit · d Delete", true, func(remote string) { a.remote = remote; a.renderRefs(); a.titles(); a.requestPreview() })
	a.modal.manageRemotes = true
}

func (a *app) manageRemote(key string) {
	m := a.modal
	if m == nil || !m.manageRemotes {
		return
	}
	selected := m.view.GetCurrentItem()
	if a.deferAction("Manage remote", func() bool { return a.modal == m && m.view.GetCurrentItem() == selected }, func() { a.manageRemote(key) }) {
		return
	}
	name := ""
	if i := m.view.GetCurrentItem(); i >= 0 && i < len(m.shown) {
		name = m.shown[i].remote
	}
	if key != "n" && !a.removeWarning(name != "", "Select a configured remote") {
		return
	}
	url := a.snapshot.RemoteURLs[name]
	root := a.runner.Root
	validate := func(newName string) guard {
		return func() error {
			if a.runner.Root != root {
				return stale
			}
			result := a.runner.Read("git", "remote", "list")
			if result.Err != nil {
				return result.Err
			}
			remotes := jj.DecodeRemotes(result)
			if key != "n" {
				if current, ok := remotes[name]; !ok || current != url {
					return errors.New("Remote changed; refresh and try again")
				}
			}
			if key == "n" || newName != name && key != "d" {
				if _, exists := remotes[newName]; exists {
					return errors.New("A remote with that name already exists")
				}
			}
			return nil
		}
	}
	if key == "d" {
		a.closeMenu()
		a.confirmRows("Delete remote "+name+"?", "Delete remote", func() {
			a.mutate(jj.RemoveRemote(name), validate(name))
		}, item{title: "Remote: " + name}, item{title: "Remove its local configuration and forget its remote bookmarks. The remote server and local commits are unchanged."})
		return
	}
	title := "Edit remote"
	if key == "n" {
		title = "Add remote"
		name, url = "", ""
	}
	a.remoteForm(title, name, url, func(newName, newURL string) {
		a.closeMenu()
		if key == "n" {
			a.mutate(jj.AddRemote(newName, newURL), validate(newName))
			return
		}
		var steps [][]string
		if newURL != url {
			steps = append(steps, jj.SetRemoteURL(name, newURL))
		}
		if newName != name {
			steps = append(steps, jj.RenameRemote(name, newName))
		}
		if len(steps) == 0 {
			return
		}
		a.execute(false, true, validate(newName), func() {
			if a.remote == name {
				a.remote = newName
			}
		}, nil, "", steps[0], steps[1:]...)
	})
}

func (a *app) remoteForm(title, name, url string, done func(string, string)) {
	fields := tview.NewFlex().SetDirection(tview.FlexRow)
	nameField := tview.NewInputField().SetLabel("Name: ").SetText(name)
	urlField := tview.NewInputField().SetLabel("URL:  ").SetText(url)
	inputs := []*tview.InputField{nameField, urlField}
	for i, field := range inputs {
		field.SetLabelColor(uiColors["metadata"]).SetFieldTextColor(tcell.ColorDefault).SetFieldBackgroundColor(tcell.ColorDefault)
		field.SetBackgroundColor(tcell.ColorDefault)
		field.SetDoneFunc(func(key tcell.Key) {
			switch key {
			case tcell.KeyEsc:
				a.closeInput()
			case tcell.KeyTab, tcell.KeyBacktab:
				a.input = inputs[1-i]
				a.screen.SetFocus(a.input)
			case tcell.KeyEnter:
				newName, newURL := strings.TrimSpace(nameField.GetText()), strings.TrimSpace(urlField.GetText())
				if newName == "" || newURL == "" {
					a.warn("Remote name and URL are required")
					return
				}
				a.closeInput()
				done(newName, newURL)
			}
		})
		fields.AddItem(field, 1, 0, i == 0)
	}
	fields.SetBackgroundColor(tcell.ColorDefault)
	form := inputForm(title+" · Tab Next · Enter Apply · Esc Cancel", "Remote configuration (does not fetch or push):", fields)
	a.showInput(centeredOverlay(form, 6, 0), nameField)
}
func (a *app) createRef() {
	wc := a.snapshot.Working()
	if !a.removeWarning(wc.ID != "" && a.tab != 1, "Use the Local or Tags tab") {
		return
	}
	if a.tab == 0 {
		a.openInput("Create Bookmark", "Name", "", func(name string) {
			if strings.TrimSpace(name) != "" {
				a.mutate(jj.CreateBookmark(name, wc.ID), a.sameChange(wc, false))
			}
		}, revisionDetail("Target (@):", wc).markup)
		return
	}
	a.chooseTarget("New tag target", wc.ID, a.createTag)
}

func (a *app) createTag(c jj.Change) {
	if !a.removeWarning(c.ID != "", "Select a revision to tag") {
		return
	}
	a.openInput("Enter Create Tag · Esc Cancel", "Name", "", func(name string) {
		if strings.TrimSpace(name) != "" {
			a.mutate(jj.CreateTag(name, c.ID), a.sameTarget(c.ID))
		}
	}, revisionDetail("Target:", c).markup)
}
func (a *app) localRef() (jj.Ref, bool) {
	r := a.ref()
	ok := r.Name != "" && r.Remote == "" && r.Target != "" && !r.Conflict
	return r, a.removeWarning(ok, "Select an unconflicted local reference")
}
func (a *app) checkoutBookmark() {
	r := a.ref()
	if !a.removeWarning(r.Target != "" && !r.Conflict && !a.workingCopyRow(), "Select an unconflicted bookmark or tag") {
		return
	}
	if a.tab == 2 {
		a.checkoutOptions("tag", r, nil)
		return
	}
	tab := a.tab
	selected := func() bool {
		return a.bindingScope() == bookmarks && a.tab == tab && a.ref() == r && a.modal == nil && a.input == nil
	}
	if a.deferAction("Check out bookmark", selected, a.checkoutBookmark) {
		return
	}
	a.backgroundNamed("Finding work to resume", func() func() {
		result := a.runner.BookmarkWork(r.Target)
		work, err := jj.DecodeChanges(result)
		return func() {
			a.record(result)
			if !selected() {
				return
			}
			if err != nil {
				a.statusNotice("Could not check for work to resume; see command log", "red")
				return
			}
			a.checkoutOptions("bookmark", r, work)
		}
	})
}

func (a *app) checkoutOptions(kind string, r jj.Ref, work []jj.Change) {
	check := a.sameRef(kind, r)
	fresh := func() { a.mutate([]string{"new", r.Target}, check) }
	title := "Check out " + r.Display() + "?"
	if len(work) == 0 {
		a.confirm(title, "Start a new working copy. Bookmarks and tags stay unchanged.", fresh)
		return
	}
	rows := []item{{title: "Cancel", pick: func() {}}}
	for _, c := range work {
		label := "Resume (edited)"
		if c.Empty {
			label = "Resume (empty)"
		}
		row := revisionDetail(label, c)
		row.pick = func() {
			available := func() error {
				current, err := jj.DecodeChanges(a.runner.BookmarkWork(r.Target))
				if err != nil || !slices.ContainsFunc(current, func(now jj.Change) bool { return now.ID == c.ID }) {
					return stale
				}
				return nil
			}
			a.mutate([]string{"edit", c.ID}, all(check, available))
		}
		rows = append(rows, row)
	}
	rows = append(rows, item{title: "Start new working copy", pick: fresh})
	a.openOverlayMenu(title, rows)
}

func (a *app) rename() {
	if a.tab != 0 {
		a.warn("Select a local bookmark")
		return
	}
	r, ok := a.localRef()
	if !ok {
		return
	}
	a.openInput("Rename Bookmark", "Name", r.Name, func(name string) {
		if strings.TrimSpace(name) != "" && r.Name != name {
			a.mutate(jj.RenameBookmark(r.Name, name), a.sameRef("bookmark", r))
		}
	}, "Rename locally; remote bookmarks are unchanged.", "Bookmark: "+tview.Escape(jj.Clean(r.Name)))
}
func (a *app) removeRef() {
	if a.tab != 2 {
		a.removeBookmark()
		return
	}
	r := a.ref()
	if !a.removeWarning(r.Name != "" && r.Remote == "", "Select a local tag") {
		return
	}
	a.confirmRows("Delete Tag?", "Delete Tag", func() {
		a.mutate([]string{"tag", "delete", "--", jj.Exact(r.Name)}, a.sameRef("tag", r))
	}, item{title: "Tag: " + r.Name}, item{title: "Delete the local tag only. Remote tags are unchanged. Commits are not abandoned."})
}

func (a *app) removeBookmark() {
	r := a.ref()
	if !a.removeWarning(a.tab == 0 && r.Name != "" && r.Remote == "", "Select a local bookmark") {
		return
	}
	choose := func(verb, details string) func() {
		return func() {
			a.confirmRows(verb+" Bookmark?", verb+" Bookmark", func() {
				a.mutate([]string{"bookmark", strings.ToLower(verb), "--", jj.Exact(r.Name)}, a.sameRef("bookmark", r))
			}, item{title: "Bookmark: " + r.Name}, item{title: details}, item{title: "Commits are not abandoned."})
		}
	}
	a.openOverlayMenu("Remove Bookmark: "+r.Name, []item{
		{title: "Cancel", pick: func() {}},
		{title: "Delete Bookmark", pick: choose("Delete", "Delete locally; deletion propagates to tracked remotes on a later push.")},
		{title: "Forget Bookmark", pick: choose("Forget", "Remove locally and untrack corresponding remote bookmarks; do not request remote deletion.")},
	})
}

func (a *app) track() {
	r := a.ref()
	if !a.removeWarning(a.tab == 1 && r.Target != "" && !r.Conflict && contains(a.snapshot.Remotes, r.Remote), "Select an unconflicted remote bookmark") {
		return
	}
	label := "Track "
	if r.Tracked {
		label = "Untrack "
	}
	a.confirm(label+r.Display()+"?", "Affects only this remote bookmark", func() { a.mutate(jj.TrackBookmark(r), a.sameRef("bookmark", r)) })
}
func authError(r jj.Result) bool {
	msg := strings.ToLower(r.Stderr)
	for _, s := range []string{"credential", "authentication", "permission denied", "terminal prompts disabled", "no tty", "could not read username", "host key verification failed"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}
func (a *app) fetch() {
	a.chooseRemote("Fetch from which remote?", false, func(remote string) {
		a.openOverlayMenu("Fetch "+remote, []item{
			{title: "Fetch only", pick: func() { a.fetchRemote(remote, false, false) }},
			{title: "Fetch and rebase…", pick: func() { a.fetchRemote(remote, true, false) }},
		})
	})
}

func (a *app) fetchRemote(remote string, update, terminal bool) {
	root := a.runner.Root
	a.execute(terminal, false, nil, nil, func(r jj.Result) {
		switch {
		case r.Err == nil:
			var next func()
			if update {
				next = func() {
					if a.runner.Root == root {
						a.rebaseFromRemote(remote)
					}
				}
			}
			a.refreshThen("Fetched "+remote, "green", next)
		case !terminal && authError(r):
			a.confirm("Retry fetch in terminal?", "Use normal terminal authentication", func() { a.fetchRemote(remote, update, true) })
		default:
			a.refresh("Fetch failed; see command log", "red")
		}
	}, "", jj.Fetch(remote))
}

func (a *app) rebaseFromRemote(remote string) {
	wc := a.snapshot.Working()
	if !a.removeWarning(wc.ID != "" && !wc.Immutable, "Working-copy change is unavailable or immutable") {
		return
	}
	root := a.runner.Root
	var rows []item
	for _, ref := range a.snapshot.Bookmarks {
		if ref.Remote != remote || !ref.Tracked || ref.Conflict || ref.Target == "" {
			continue
		}
		rows = append(rows, item{title: ref.Display(), pick: func() {
			if len(wc.Parents) == 1 && wc.Parents[0] == ref.Target {
				a.notice("Working copy is already based on " + ref.Display())
				return
			}
			if wc.ID == ref.Target {
				a.warn("Working copy is the destination revision")
				return
			}
			a.previewFetchRebase(wc, ref, root)
		}})
	}
	if len(rows) == 0 {
		a.warn("Fetched " + remote + "; no unconflicted tracked bookmarks available for rebase")
		return
	}
	if len(rows) == 1 {
		rows[0].pick()
		return
	}
	a.openOverlayMenu("Rebase local branch from "+remote, rows)
}

func (a *app) previewFetchRebase(wc jj.Change, ref jj.Ref, root string) {
	if a.deferAction("Preview branch rebase", nil, func() { a.previewFetchRebase(wc, ref, root) }) {
		return
	}
	revset := "descendants(roots(" + ref.Target + ".." + wc.ID + "))"
	a.backgroundNamed("Reading branch rebase", func() func() {
		result := a.runner.Changes(revset)
		changes, err := jj.DecodeChanges(result)
		return func() {
			a.record(result)
			if a.runner.Root != root || a.snapshot.Working().ID != wc.ID {
				a.warn("Working copy changed; fetch and rebase again")
				return
			}
			if err != nil || len(changes) == 0 {
				a.warn("Could not determine the branch to rebase; see command log")
				return
			}
			target := ref.Revision()
			onto := revisionRow("Onto: "+ref.Display(), target, shortRevisionIDs(target))
			details := []item{revisionDetail("Working copy:", wc), onto,
				{title: "Rebase local branch and its descendants. Preserve changes; conflicts may need resolution. No push."}}
			for _, c := range changes {
				if c.Immutable {
					a.warn("Branch includes immutable commits; rebase cancelled")
					return
				}
				details = append(details, revisionDetail("Move:", c))
			}
			a.confirmRows("Rebase local branch onto "+ref.Display()+"?", "Rebase branch", func() {
				validate := func() error {
					if a.runner.Root != root {
						return stale
					}
					now, err := a.lookup("@")
					if err != nil || now.ID != wc.ID || now.Immutable {
						return stale
					}
					if err := a.sameRef("bookmark", ref)(); err != nil {
						return err
					}
					current, err := jj.DecodeChanges(a.runner.Changes(revset))
					if err != nil || len(current) != len(changes) {
						return stale
					}
					for i := range current {
						if current[i].ID != changes[i].ID || current[i].Immutable {
							return stale
						}
					}
					return nil
				}
				a.mutate(jj.Rebase(wc.ID, ref.Target), validate)
			}, details...)
		}
	})
}
func (a *app) push() {
	r, ok := a.localRef()
	if !ok {
		return
	}
	kind := "bookmark"
	if a.tab == 2 {
		kind = "tag"
	}
	a.chooseRemote("Push "+r.Name+" to which remote?", false, func(remote string) {
		args := jj.Push(kind, r.Name, remote)
		check := a.sameRef(kind, r)
		if kind == "tag" {
			check = all(check, func() error {
				rows, err := jj.DecodeRefs(a.runner.Refs(kind))
				if err != nil {
					return stale
				}
				for _, other := range rows {
					if other.Name == r.Name && other.Remote == remote && (other.Conflict || other.Target != r.Target) {
						return errors.New("Remote tag already points elsewhere; not pushing")
					}
				}
				return nil
			})
		}
		dry := append(append([]string(nil), args...), "--dry-run")
		var confirmPush func(jj.Result, bool)
		confirmPush = func(result jj.Result, terminal bool) {
			if result.Err != nil {
				if !terminal && authError(result) {
					a.confirm("Retry dry run in terminal?", "Preview only; this will not push", func() {
						a.execute(true, false, check, nil, func(r jj.Result) { confirmPush(r, true) }, "", dry)
					})
					return
				}
				a.openOverlayMenu("Push dry run failed", outputRows(strings.TrimSpace(a.runner.Redact(result.Stdout+"\n"+result.Stderr))))
				return
			}
			summary := strings.TrimSpace(a.runner.Redact(result.Stdout + "\n" + result.Stderr))
			if !terminal && nothingChanged(summary) {
				a.openOverlayMenu("Nothing to push", []item{
					{title: "Close", pick: func() {}},
					{title: r.Name + " already matches " + remote},
				})
				return
			}
			if terminal {
				summary = "Dry-run result was displayed in the terminal."
			}
			rows := []item{{title: "Cancel", pick: func() {}}, {title: "Push " + r.Name + " → " + remote, pick: func() {
				a.execute(terminal, false, check, nil, func(real jj.Result) {
					if !terminal && real.Err != nil && authError(real) {
						a.confirm("Retry push in terminal?", "Revalidate the same "+kind+" and remote, then push", func() { a.execute(true, true, check, nil, nil, "", args) })
					} else if real.Err != nil {
						a.refresh("Push failed; see command log", "red")
					} else {
						a.refresh("Pushed "+r.Name, "green")
					}
				}, "", args)
			}}}
			for _, line := range strings.Split(summary, "\n") {
				rows = append(rows, item{title: line})
			}
			a.openOverlayMenu("Push dry-run result", rows)
		}
		a.execute(false, false, check, nil, func(r jj.Result) { confirmPush(r, false) }, "", dry)
	})
}
func (a *app) openBookmarkHistory() {
	if a.workingCopyRow() {
		a.openWorkingFiles()
		return
	}
	r := a.ref()
	if !a.removeWarning(r.Target != "" && !r.Conflict, "Select an unconflicted reference") {
		return
	}
	stillSelected := func() bool {
		return a.bindingScope() == bookmarks && a.modal == nil && a.input == nil &&
			a.ref() == r
	}
	if a.deferAction("Open bookmark history", stillSelected, a.openBookmarkHistory) {
		return
	}
	a.backgroundNamed("Loading bookmark history", func() func() {
		result := a.runner.RefHistory(r.Target)
		entries, err := jj.DecodeHistory(result)
		if err != nil {
			if result.Err == nil {
				result.Stdout = ""
				result.Stderr = err.Error()
			}
			result.Err = err
		}
		return func() {
			a.record(result)
			if !stillSelected() {
				return
			}
			if err != nil {
				a.statusNotice("Could not load history; see command log", "red")
				return
			}
			a.showBookmarkHistory(r, entries)
		}
	})
}

func (a *app) showBookmarkHistory(r jj.Ref, entries []jj.Change) {
	a.refHistory = &changeHistory{
		ref: r, list: revisionListView(), entries: entries, historyLimit: a.runner.HistoryLimit,
		changesMinimized: a.minimized[changes],
	}
	a.minimized[changes] = true
	a.renderBookmarkHistory()
	a.setFocus(bookmarks)
}

func (a *app) closeBookmarkHistory() {
	if a.refHistory != nil {
		a.minimized[changes] = a.refHistory.changesMinimized
		a.refHistory = nil
	}
}

func (a *app) chooseTarget(title, first string, pick func(jj.Change)) {
	a.openMenu(title, a.targetRows(first, pick))
	a.modal.targetFirst, a.modal.targetPick = first, pick
	a.renderMenu()
}

func (a *app) targetRows(first string, pick func(jj.Change)) []item {
	seen := map[string]bool{}
	names := revisionRefNames(a.snapshot, true)
	var named []jj.Change
	for _, refs := range [][]jj.Ref{a.snapshot.Bookmarks, a.snapshot.Tags} {
		for _, r := range refs {
			if r.Conflict || r.Target == "" || r.Remote == "git" {
				continue
			}
			named = append(named, r.Revision())
		}
	}
	byID := make(map[string]jj.Change, len(a.snapshot.Changes))
	for _, c := range a.snapshot.Changes {
		byID[c.ID] = c
	}
	var rows []item
	add := func(c jj.Change) {
		if c.ID == "" || seen[c.ID] {
			return
		}
		seen[c.ID] = true
		label := strings.Join(names[c.ID], " ")
		markup, _ := changeRowLabels(c, label, false)
		if c.GraphHeader != "" {
			markup, _ = changeRowLabels(c, label, true)
			markup += "  " + tview.Escape(jj.Clean(c.Description))
			if label != "" {
				markup += " [fuchsia]" + tview.Escape(jj.Clean(label)) + "[-]"
			}
		}
		rows = append(rows, item{
			title: shortChange(c), markup: markup,
			search: c.ID + " " + c.Change + " " + label, pick: func() { pick(c) },
		})
	}
	if wc := a.snapshot.Working(); wc.ID == first {
		add(wc)
	}
	for _, c := range a.snapshot.Changes {
		if c.GraphHeader != "" {
			add(c)
		}
	}
	for _, c := range named {
		if full, ok := byID[c.ID]; ok {
			c = full
		}
		add(c)
	}
	for _, c := range a.snapshot.Changes {
		add(c)
	}
	return rows
}
func (a *app) sameTarget(id string) guard {
	return func() error {
		if _, err := a.lookup("present(" + id + ") & ::visible_heads()"); err != nil {
			return stale
		}
		return nil
	}
}
func (a *app) followLabel() string {
	if !a.follow.FollowNearest {
		return ""
	}
	wc := a.snapshot.Working()
	name, best := "", -1
	for _, ref := range a.snapshot.Bookmarks {
		if ref.Remote != "" || ref.Conflict || ref.Target == "" {
			continue
		}
		distance := -1
		if d, ok := a.bookmarkDistances[0][ref.Target]; ok && d.Ahead == 0 {
			distance = d.Behind
		}
		if ref.Target == wc.ID {
			distance = 0
		} else if distance < 0 && slices.Contains(wc.Parents, ref.Target) {
			distance = 1
		}
		if distance < 0 || best >= 0 && distance > best {
			continue
		}
		if best == distance {
			name = ""
		} else {
			name, best = ref.Name, distance
		}
	}
	label := "[follows nearest]"
	if name != "" {
		label = "[follows " + jj.Clean(name) + "]"
	}
	label = tview.Escape(label)
	if time.Now().Before(a.followUntil) {
		return " [green]" + label + "[-]"
	}
	return " " + badgeTag() + label + "[-::-]"
}

func (a *app) followMenu() {
	state := "On"
	if a.follow.FollowNearest {
		state = "Off"
	}
	a.openOverlayMenu("Working copy bookmark", []item{
		{title: "Follow nearest on commit: " + state, pick: func() {
			enabled := !a.follow.FollowNearest
			if err := config.SaveFollow(enabled); err != nil {
				a.warn("Could not save follow setting: " + err.Error())
				return
			}
			a.follow.FollowNearest = enabled
			a.renderRefs()
		}},
		{title: "Tug nearest bookmark now", pick: func() {
			a.withNearestBookmark(func(ref jj.Ref) {
				if ref.Name == "" {
					a.warn("No ancestor bookmark to tug")
					return
				}
				wc := a.snapshot.Working()
				if len(wc.Parents) != 1 {
					a.warn("Working copy must have exactly one parent")
					return
				}
				a.confirmRows("Tug "+ref.Name+"?", "Move bookmark", func() {
					a.mutate(jj.Tug(ref.Name, wc.Parents[0]), all(a.sameRef("bookmark", ref), a.sameChange(wc, false)))
				}, item{title: "Move to the working-copy parent (@-)."})
			})
		}},
	})
}

func (a *app) withNearestBookmark(done func(jj.Ref)) {
	wc := a.snapshot.Working()
	if wc.ID == "" {
		a.warn("Working copy is unavailable")
		return
	}
	if a.deferAction("Find nearest bookmark", nil, func() { a.withNearestBookmark(done) }) {
		return
	}
	a.background(func() func() {
		result := a.runner.Changes("heads(::commit_id(" + wc.ID + ") & bookmarks())")
		changes, err := jj.DecodeChanges(result)
		refsResult := a.runner.Refs("bookmark")
		refs, refsErr := jj.DecodeRefs(refsResult)
		distances, distanceResult := a.runner.BookmarkDistances(wc.ID, false)
		best := -1
		var candidates []jj.Ref
		for _, change := range changes {
			distance, ok := distances[change.ID]
			if !ok || distance.Ahead != 0 {
				continue
			}
			if best >= 0 && distance.Behind > best {
				continue
			}
			if best < 0 || distance.Behind < best {
				candidates = nil
				best = distance.Behind
			}
			for _, ref := range refs {
				if ref.Remote == "" && ref.Conflict && slices.Contains(change.Bookmarks, ref.Name) {
					err = errors.New("Nearest bookmark is conflicted")
				}
				if ref.Remote == "" && !ref.Conflict && ref.Target == change.ID {
					candidates = append(candidates, ref)
				}
			}
		}
		return func() {
			a.record(result, refsResult, distanceResult)
			if a.snapshot.Working().ID != wc.ID || a.input != nil || a.modal != nil {
				return
			}
			if err != nil || refsErr != nil || distanceResult.Err != nil {
				a.warn("Could not find nearest bookmark; action not run")
				return
			}
			if len(candidates) == 0 {
				done(jj.Ref{})
				return
			}
			if len(candidates) == 1 {
				done(candidates[0])
				return
			}
			var rows []item
			for _, ref := range candidates {
				rows = append(rows, item{title: ref.Name, pick: func() { done(ref) }})
			}
			a.openOverlayMenu("Follow which nearest bookmark?", append([]item{{title: "Cancel", pick: func() {}}}, rows...))
		}
	})
}

func (a *app) executeFollowing(options commitOptions, args []string, validate guard, success func()) {
	runner := a.runner.WithReversePatch(options.reverse)
	if !a.follow.FollowNearest {
		a.runCommand(runner, options.interactive, true, validate, success, nil, "", args)
		return
	}
	wc := a.snapshot.Working()
	if len(wc.Parents) != 1 {
		a.warn("Follow requires a working copy with exactly one parent")
		return
	}
	a.withNearestBookmark(func(ref jj.Ref) {
		if ref.Name == "" {
			a.runCommand(runner, options.interactive, true, validate, success, nil, "", args)
			return
		}
		check := all(validate, a.sameChange(wc, false), a.sameRef("bookmark", ref))
		a.runCommand(runner, options.interactive, false, check, nil, func(result jj.Result) {
			if result.Err != nil {
				a.refresh("Command failed; see command log", "red")
				return
			}
			if success != nil {
				success()
			}
			moved := false
			tugArgs := jj.Tug(ref.Name, "@-")
			a.execute(false, true, func() error {
				refs, err := jj.DecodeRefs(a.runner.Refs("bookmark"))
				if err != nil {
					return err
				}
				current, err := a.lookup("@")
				if err != nil || len(current.Parents) != 1 {
					return stale
				}
				tugArgs[4] = current.Parents[0]
				moved = ref.Target != current.Parents[0]
				for _, other := range refs {
					if other.Name == ref.Name && other.Remote == "" && !other.Conflict {
						if other.Target == current.Parents[0] {
							return nil
						}
						if other.Target != ref.Target {
							return stale
						}
						return nil
					}
				}
				return stale
			}, func() {
				if moved && (a.follow.FollowFlash == nil || *a.follow.FollowFlash) {
					a.followUntil = time.Now().Add(800 * time.Millisecond)
					time.AfterFunc(800*time.Millisecond, func() {
						a.screen.QueueUpdateDraw(func() {
							if !a.quitting {
								a.renderRefs()
							}
						})
					})
				}
			}, nil, "", tugArgs)
		}, "", args)
	})
}

func (a *app) tug() {
	if a.tab == 0 && a.workingCopyRow() {
		a.followMenu()
		return
	}
	if a.tab != 0 {
		a.warn("Select a local bookmark")
		return
	}
	r, ok := a.localRef()
	if !ok {
		return
	}
	wc := a.snapshot.Working()
	confirm := func(id string, parent bool) {
		if id == r.Target {
			a.warn("Bookmark already points there")
			return
		}
		validate := all(a.sameRef("bookmark", r), a.sameTarget(id))
		if parent {
			validate = all(validate, func() error {
				c, err := a.lookup("@")
				if err != nil || len(c.Parents) != 1 || c.Parents[0] != id {
					return stale
				}
				return nil
			})
		}
		from := r.Revision()
		to := jj.Change{ID: id}
		for _, ref := range a.snapshot.Bookmarks {
			if ref.Target == id {
				to = ref.Revision()
				break
			}
		}
		for _, c := range a.snapshot.Changes {
			switch c.ID {
			case r.Target:
				from = c
			case id:
				to = c
			}
		}
		a.confirmRows("Tug "+r.Name+"?", "Move bookmark", func() {
			a.execute(false, true, validate, nil, func(result jj.Result) {
				if result.Err != nil && strings.Contains(result.Stderr, "--allow-backwards") {
					a.confirmBackwardBookmark(r, from, to, validate)
					return
				}
				message, color := "Bookmark moved", "green"
				if result.Err != nil {
					message, color = "Command failed; see command log", "red"
				}
				a.refresh(message, color)
			}, "", jj.Tug(r.Name, id))
		},
			revisionDetail("From:", from), revisionDetail("To:  ", to))
	}
	pickTarget := func(title string) {
		a.chooseTarget(title+" · / Search", "", func(c jj.Change) { confirm(c.ID, false) })
		a.modal.overlayHeight = min(12, a.modal.view.GetItemCount()+2)
		a.showMenu()
	}
	if len(wc.Parents) == 1 {
		id := wc.Parents[0]
		a.openOverlayMenu("Tug "+r.Name, []item{
			{title: "Use @- (working-copy parent)", search: id, pick: func() { confirm(id, true) }},
			{title: "Pick another revision", pick: func() { pickTarget("Tug target") }},
		})
	} else {
		pickTarget("Pick tug target (@- is not unique)")
	}
}
func (a *app) confirmBackwardBookmark(ref jj.Ref, from, to jj.Change, validate guard) {
	a.confirmRows("Allow backwards move of "+ref.Name+"?", "Move bookmark with --allow-backwards", func() {
		a.mutate(jj.TugBackwards(ref.Name, to.ID), validate)
	}, revisionDetail("From:", from), revisionDetail("To:  ", to),
		item{title: "The target is not a descendant of the current bookmark. Move the bookmark anyway; commits and files are not changed."})
}

func (a *app) rebase() {
	if a.tab != 0 {
		a.warn("Select a local bookmark")
		return
	}
	r, ok := a.localRef()
	if !ok {
		return
	}
	a.rebaseBranch(r.Name, r.Target, a.sameRef("bookmark", r))
}

func (a *app) rebaseWorkingCopy() {
	wc := a.snapshot.Working()
	if !a.removeWarning(wc.ID != "" && !wc.Immutable, "Working-copy change is unavailable or immutable") {
		return
	}
	a.rebaseBranch("working-copy branch (@)", wc.ID, func() error {
		current, err := a.lookup("@")
		if err != nil || current.ID != wc.ID || current.Immutable {
			return stale
		}
		return nil
	})
}

func (a *app) rebaseBranch(source, id string, validate guard) {
	a.chooseTarget("Rebase "+source+" onto…", "", func(c jj.Change) {
		if c.ID == id {
			a.warn("Source and destination are the same")
			return
		}
		a.confirmRows("Rebase "+source+"?", "Rebase branch", func() {
			a.mutate(jj.Rebase(id, c.ID), all(validate, a.sameTarget(c.ID)))
		}, revisionDetail("Onto:", c), item{title: "JJ moves the destination-relative branch"})
	})
}
