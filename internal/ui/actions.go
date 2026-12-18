package ui

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"

	"lj/internal/jj"
)

type guard func() error

func (a *app) cancelAction() {
	control := a.runner.Control
	if control == nil {
		a.warn("No cancellable command is running")
		return
	}
	stop := func(force bool) {
		if err := control.Cancel(force); err != nil {
			a.warn("Could not stop command: " + err.Error())
			return
		}
		a.statusNotice("Cancellation requested; Ctrl+C again for force stop", "yellow")
	}
	if control.Cancelled() {
		a.openMenuAt("Force stop running action?", []item{
			{title: "Keep waiting", pick: func() {}},
			{title: "Force stop", pick: func() { stop(true) }},
			{title: "Completed changes are not undone. GUI editors may remain open."},
		}, 6)
		return
	}
	stop(false)
}

func (a *app) execute(terminal, refresh bool, validate guard, success func(), next func(jj.Result), label string, args []string, followups ...[]string) {
	a.runCommand(a.runner, terminal, refresh, validate, success, next, label, args, followups...)
}

func (a *app) runCommand(runner jj.Runner, terminal, refresh bool, validate guard, success func(), next func(jj.Result), label string, args []string, followups ...[]string) {
	if a.deferAction("Run command", nil, func() { a.runCommand(runner, terminal, refresh, validate, success, next, label, args, followups...) }) {
		return
	}
	a.busy = true
	a.titles()
	run := func() jj.Result {
		if label != "" {
			return a.runner.Custom(label, terminal, args)
		}
		result := runner.JJ(false, terminal, args...)
		for _, step := range followups {
			if result.Err != nil {
				break
			}
			next := a.runner.JJ(false, terminal, step...)
			result.Args = append(result.Args, append([]string{";"}, next.Args...)...)
			result.Stdout += next.Stdout
			result.Stderr += next.Stderr
			result.Err = next.Err
			result.Duration += next.Duration
			if next.Err != nil {
				result.Stderr += "\nAn earlier step completed. The previous working-copy change is preserved; inspect the current state before retrying.\n"
			}
		}
		return result
	}
	finish := func(r jj.Result) {
		a.busy = false
		a.record(r)
		if next != nil {
			next(r)
			return
		}
		if success != nil && r.Err == nil {
			success()
		}
		message, color := "Command completed", "green"
		if r.Err != nil {
			message, color = "Command failed; see command log", "red"
		}
		if errors.Is(r.Err, jj.ErrCancelled) {
			message, color = "Action cancelled; completed changes are preserved", "yellow"
		}
		if label != "" && !terminal {
			a.output(label, r.Stdout+"\n"+r.Stderr)
			if r.Err != nil {
				a.statusNotice(message, color)
			}
		}
		if refresh {
			a.refresh(message, color)
		} else {
			a.statusNotice(message, color)
		}
	}
	a.backgroundNamed("Running command", func() func() {
		var err error
		var preflight []jj.Result
		if validate != nil {
			res := a.runner.JJ(true, false, "status")
			preflight = append(preflight, res)
			if res.Err != nil {
				err = errors.New("Could not refresh workspace before the action")
			} else {
				err = validate()
			}
		}
		if err != nil {
			return func() {
				a.record(preflight...)
				a.record(jj.Result{Args: append([]string{"jj"}, args...), Err: err, Stderr: "Action blocked before execution: " + err.Error()})
				a.busy = false
				a.refresh("Action not run: "+err.Error()+"; see command log", "red")
			}
		}
		if !terminal {
			r := run()
			return func() { a.record(preflight...); finish(r) }
		}
		return func() {
			a.record(preflight...)
			var r jj.Result
			interrupts := make(chan os.Signal, 1)
			signal.Notify(interrupts, os.Interrupt)
			defer signal.Stop(interrupts)
			if !a.screen.Suspend(func() { r = run() }) {
				r = jj.Result{Args: args, Label: label, Err: errors.New("could not suspend terminal")}
				if label == "" {
					r.Args = append([]string{"jj"}, args...)
				}
				a.busy = false
				a.record(r)
				a.statusNotice("Could not hand off the terminal; command not run", "red")
				return
			}
			finish(r)
		}
	})
}
func (a *app) operationAction(restore bool) {
	log := &a.operationLog
	if a.focus != changes || !log.active || log.head == "" {
		a.warn("Load the operation log before undo or restore")
		return
	}
	if a.deferAction("Operation action", nil, func() { a.operationAction(restore) }) {
		return
	}
	head := log.head
	args := []string{"undo"}
	title := "Undo latest operation?"
	details := "Undo the latest repository operation, not the selected row. Working-copy files and bookmarks can change."
	if restore {
		i := log.list.GetCurrentItem()
		if i < 0 || i >= len(log.shown) {
			a.warn("Select an operation to restore")
			return
		}
		op := log.shown[i]
		if op.ID == head {
			a.notice("Already at the selected operation")
			return
		}
		args = []string{"op", "restore", op.ID}
		title = "Restore selected operation?"
		details = "Restore repository state to " + op.ID + ". Working-copy files, bookmarks, and remote-tracking state can change. Later history remains recoverable."
	}
	a.confirm(title, details, func() {
		a.mutate(args, a.sameOperation(head))
	})
}

func (a *app) sameOperation(id string) guard {
	return func() error {
		result := a.runner.CurrentOperation()
		if result.Err != nil || strings.TrimSpace(result.Stdout) != id {
			return stale
		}
		return nil
	}
}

func (a *app) mutate(args []string, validate guard) {
	a.execute(false, true, validate, nil, nil, "", args)
}
func (a *app) lookup(rev string) (jj.Change, error) { return jj.Lookup(a.runner.Changes(rev)) }

var stale = errors.New("Selection changed; review it again")

func (a *app) sameChange(c jj.Change, checkBookmarks bool) guard {
	return func() error {
		now, err := a.lookup("commit_id(" + c.ID + ") & ::visible_heads()")
		if err != nil || now.ID != c.ID || now.Immutable != c.Immutable || checkBookmarks && !slices.Equal(now.Bookmarks, c.Bookmarks) {
			return stale
		}
		return nil
	}
}
func (a *app) sameRef(kind string, r jj.Ref) guard {
	return func() error {
		rows, err := jj.DecodeRefs(a.runner.Refs(kind))
		if err != nil {
			return stale
		}
		for _, row := range rows {
			if row == r {
				return nil
			}
		}
		return stale
	}
}
func all(guards ...guard) guard {
	return func() error {
		for _, g := range guards {
			if err := g(); err != nil {
				return err
			}
		}
		return nil
	}
}
func (a *app) removeWarning(ok bool, message string) bool {
	if !ok {
		a.warn(message)
	}
	return ok
}

func (a *app) changeWorkingCopy(edit bool) {
	p, scope := a.focus, a.bindingScope()
	c := a.changeInPane(p)
	if !a.removeWarning(c.ID != "", "Select a change first") {
		return
	}
	if a.deferAction("Change working copy", func() bool { return a.focus == p && a.bindingScope() == scope && a.changeInPane(p).ID == c.ID }, func() { a.changeWorkingCopy(edit) }) {
		return
	}
	if !edit {
		if c.Working {
			a.executeFollowing(commitOptions{}, []string{"new", c.ID}, a.sameChange(c, false), nil)
		} else {
			a.mutate([]string{"new", c.ID}, a.sameChange(c, false))
		}
		return
	}
	if !a.removeWarning(!c.Immutable, "Select a mutable change to edit") || !a.removeWarning(!c.Working, "This change is already the working copy") {
		return
	}
	a.confirmRows("Edit selected change?", "Make this change @", func() {
		a.mutate([]string{"edit", c.ID}, a.sameChange(c, false))
	}, revisionDetail("Target:", c))
}

func reorderPublished(result jj.Result, child, parent string) (bool, error) {
	rows, err := jj.DecodeChanges(result)
	if err != nil {
		return false, err
	}
	var published, found bool
	for _, c := range rows {
		switch c.ID {
		case parent:
			published = true
		case child:
			found = !c.Immutable
		default:
			return false, errors.New("Cannot reorder across a branch point")
		}
	}
	if !found {
		return false, stale
	}
	return published, nil
}

func (a *app) reorder(delta int) {
	if a.deferAction("Reorder change", nil, func() { a.reorder(delta) }) {
		return
	}
	stackVisible := func() bool {
		return len(a.markedChanges) == 0 && a.commitFilter == nil && a.filters[changes] == "" && a.foldedAt == ""
	}
	if !stackVisible() {
		a.warn("Clear marks and filters and expand history before reordering")
		return
	}
	i := a.log.GetCurrentItem()
	j := i + delta
	if i < 0 || i >= len(a.changesShown) || j < 0 || j >= len(a.changesShown) {
		a.warn("No adjacent change in this direction")
		return
	}
	child, parent := a.changesShown[min(i, j)], a.changesShown[max(i, j)]
	if child.Immutable || parent.Immutable {
		a.warn("Cannot reorder immutable changes")
		return
	}
	if len(child.Parents) != 1 || child.Parents[0] != parent.ID || len(parent.Parents) != 1 {
		a.warn("Reorder requires adjacent changes in a linear stack")
		return
	}
	direction := "down"
	if delta < 0 {
		direction = "up"
	}
	selected, neighbor := a.changesShown[i].ID, a.changesShown[j].ID
	p := "commit_id(" + parent.ID + ") & ::visible_heads() & mutable()"
	query := "children(" + p + ") | (" + p + " & ::remote_bookmarks())"
	a.background(func() func() {
		result := a.runner.Changes(query)
		published, err := reorderPublished(result, child.ID, parent.ID)
		return func() {
			a.record(result)
			if a.bindingScope() != changes || a.modal != nil || a.input != nil || a.log.GetCurrentItem() != i ||
				a.change().ID != selected || j >= len(a.changesShown) || a.changesShown[j].ID != neighbor || !stackVisible() {
				return
			}
			if err != nil {
				a.warn(err.Error())
				return
			}
			details := []item{revisionDetail("Now above:", child), revisionDetail("Now below:", parent),
				{title: "Swaps these changes and rebases descendants. Conflicts are possible."},
				{title: "Bookmarks and @ follow their changes, not stack positions."}}
			action := "Move " + direction
			if published {
				action = "Rewrite published history locally"
				details = append(details, item{title: "A remote bookmark contains this history. Pushing can disrupt collaborators."})
			}
			a.confirmRows("Move change "+direction+"?", action, func() {
				check := func() error {
					current, err := reorderPublished(a.runner.Changes(query), child.ID, parent.ID)
					if err != nil || current != published {
						return stale
					}
					return nil
				}
				a.mutate([]string{"rebase", "--revisions", child.ID, "--insert-before", parent.ID}, check)
			}, details...)
		}
	})
}

func (a *app) split() {
	c := a.change()
	if !a.removeWarning(c.Working && !c.Immutable, "Select the working-copy change (@)") {
		return
	}
	a.execute(true, true, all(a.sameChange(c, false), func() error {
		now, err := a.lookup("@")
		if err != nil || now.ID != c.ID {
			return stale
		}
		return nil
	}), nil, nil, "", []string{"split", "--interactive", "--revision", "@"})
}
func (a *app) stackSources(p pane) []jj.Change {
	if len(*a.revisionMarks(p)) > 0 {
		return a.markedChangeRows(p)
	}
	return []jj.Change{a.changeInPane(p)}
}

func stackParent(sources []jj.Change) string {
	byID := make(map[string]jj.Change, len(sources))
	parents := make(map[string]bool, len(sources))
	for _, c := range sources {
		if c.ID == "" || len(c.Parents) != 1 {
			return ""
		}
		byID[c.ID] = c
		parents[c.Parents[0]] = true
	}
	for _, c := range sources {
		if parents[c.ID] {
			continue
		}
		id := c.ID
		for range sources {
			if next, ok := byID[id]; ok {
				id = next.Parents[0]
			} else {
				return ""
			}
		}
		if _, ok := byID[id]; !ok {
			return id
		}
	}
	return ""
}

func (a *app) runMarked(label string, args []string, check guard, marks map[string]bool) {
	a.execute(false, true, check, nil, func(r jj.Result) {
		if r.Err != nil {
			a.refresh(label+" failed or interrupted; see command log", "red")
			return
		}
		body := strings.TrimSpace(r.Stdout + "\n" + r.Stderr)
		if args[0] == "absorb" && nothingChanged(body) {
			prefix, _, _ := strings.Cut(jj.Clean(body), "Nothing changed")
			a.resultPopup("No edits absorbed", prefix+absorbHint+"\nPress Esc to return to Files, then c to commit the marked edits separately.")
			a.refresh("No edits absorbed", "yellow")
			return
		}
		clear(marks)
		a.resultPopup(label+" completed", body)
		a.refresh(label+" completed", "green")
	}, "", args)
}

func (a *app) cherryPick() {
	if a.deferAction("Cherry-pick", nil, a.cherryPick) {
		return
	}
	marks := a.revisionMarks(a.focus)
	sources := a.stackSources(a.focus)
	if stackParent(sources) == "" || len(*marks) > len(sources) {
		a.warn("Select one change or a contiguous stack without merges")
		return
	}
	wc := a.snapshot.Working()
	confirm := func(target jj.Change, insert bool) {
		if target.ID == "" || insert && target.Immutable {
			a.warn("Cherry-pick destination unavailable or protected")
			return
		}
		flag, label := "--onto", "Onto:"
		note := "Creates a new child. The working copy and bookmarks stay in place."
		check := a.sameTarget(target.ID)
		if insert {
			flag, label = "--insert-before", "Before @:"
			note = "Rebases @ and its descendants onto the copies. Bookmarks follow their changes."
			check = a.sameWorkingCopy(wc)
		}
		args := []string{"duplicate", flag, target.ID}
		guards := []guard{check}
		var details []item
		for _, c := range sources {
			if c.ID == target.ID {
				a.warn("Choose a destination outside the selected changes")
				return
			}
			args = append(args, c.ID)
			guards = append(guards, a.sameChange(c, false))
			details = append(details, revisionDetail("Copy:", c))
		}
		details = append(details, revisionDetail(label, target), item{title: note}, item{title: "Conflicts are possible."})
		a.confirmRows("Cherry-pick changes?", "Cherry-pick", func() {
			a.runMarked("Cherry-pick", args, all(guards...), *marks)
		}, details...)
	}
	a.openOverlayMenu("Cherry-pick", []item{
		{title: "Into current stack (before @)", pick: func() { confirm(wc, true) }},
		{title: "Onto another revision…", pick: func() {
			a.chooseTarget("Cherry-pick onto", wc.ID, func(c jj.Change) { confirm(c, false) })
		}},
		{title: "Cancel", pick: func() {}},
	})
}

func (a *app) squash() {
	if a.deferAction("Squash changes", nil, a.squash) {
		return
	}
	sources := a.stackSources(changes)
	if slices.ContainsFunc(sources, func(c jj.Change) bool { return c.Immutable }) {
		a.warn("Cannot squash: selected change is immutable (protected history)")
		return
	}
	parentID := stackParent(sources)
	if !a.removeWarning(parentID != "", "Squash needs a contiguous stack of mutable changes with one parent each") {
		return
	}
	a.background(func() func() {
		raw := a.runner.Changes(parentID)
		p, err := jj.Lookup(raw)
		return func() {
			a.record(raw)
			if a.bindingScope() != changes || a.modal != nil || a.input != nil || !slices.EqualFunc(sources, a.stackSources(changes), func(x, y jj.Change) bool { return x.ID == y.ID }) {
				return
			}
			if err != nil || p.Immutable {
				a.warn("Cannot squash: parent is immutable or unavailable")
				return
			}
			args := []string{"squash", "--into", p.ID}
			guards := []guard{a.sameChange(p, false)}
			for _, c := range sources {
				args = append(args, "--from", c.ID)
				guards = append(guards, a.sameChange(c, false))
			}
			from := revisionDetail("From:", sources[0])
			if len(sources) > 1 {
				from = item{title: fmt.Sprintf("From: %d marked changes", len(sources))}
			}
			detail := "Source changes are removed"
			if slices.ContainsFunc(sources, func(c jj.Change) bool { return c.Working }) {
				detail += "; @ becomes a fresh working copy"
			}
			a.confirmRows("Squash into parent?", "Squash into parent", func() {
				a.execute(true, true, all(guards...), func() {
					clear(a.markedChanges)
					a.squashFocus = p.Change
				}, nil, "", args)
			}, from, revisionDetail("To:  ", p), item{title: detail})
		}
	})
}
func (a *app) reword() {
	c := a.change()
	if c.Immutable {
		a.warn("Cannot reword: selected change is immutable (protected history)")
		return
	}
	if !a.removeWarning(c.ID != "", "Select a change to reword") {
		return
	}
	if a.deferAction("Reword change", func() bool { return a.change().ID == c.ID }, a.reword) {
		return
	}
	a.backgroundNamed("Loading description", func() func() {
		message, result, err := a.runner.Description(c.ID)
		return func() {
			a.record(result)
			if a.bindingScope() != changes || a.modal != nil || a.input != nil || a.change().ID != c.ID {
				return
			}
			if err != nil {
				a.statusNotice("Could not load description; see command log", "red")
				return
			}
			a.descriptionInput("Save", revisionDetail("Change:", c).markup, message, func(updated string) {
				if updated == message {
					a.notice("Description unchanged")
					return
				}
				a.mutate([]string{"describe", "--message=" + updated, c.ID}, a.sameChange(c, false))
			})
		}
	})
}

func (a *app) abandon() {
	c := a.change()
	if c.Immutable {
		a.warn("Cannot abandon: selected change is immutable (protected history)")
		return
	}
	if !a.removeWarning(c.ID != "", "Select a change to abandon") {
		return
	}
	detail := "Descendants are rebased"
	if len(c.Bookmarks) > 0 {
		detail += "; move bookmarks: " + strings.Join(c.Bookmarks, ", ")
	}
	if c.Working {
		detail += "; @ becomes a fresh working copy"
	}
	a.confirmRows("Abandon change?", "Abandon change", func() {
		a.execute(false, false, a.sameChange(c, true), nil, func(r jj.Result) {
			if r.Err == nil {
				a.refresh("Abandoned change. Use jj undo to recover immediately.", "green")
			} else {
				a.refresh("Abandon failed; see command log", "red")
			}
		}, "", []string{"abandon", "--retain-bookmarks", c.ID})
	}, revisionDetail("Change:", c), item{title: detail})
}
func shortChange(c jj.Change) string { return fmt.Sprintf("%s %s", clip(c.Change, 8), c.Description) }

func (a *app) resetWorkingCopy() {
	var target jj.Change
	var check guard
	if a.focus == bookmarks && a.refHistory == nil {
		r := a.ref()
		if !a.removeWarning(r.Target != "" && !r.Conflict && !a.workingCopyRow(), "Select an unconflicted bookmark or tag") {
			return
		}
		target = jj.Change{ID: r.Target, Change: r.Change}
		kind := "bookmark"
		if a.tab == 2 {
			kind = "tag"
		}
		check = a.sameRef(kind, r)
	} else {
		target = a.changeInPane(a.focus)
		if !a.removeWarning(target.ID != "", "Select a revision first") {
			return
		}
		check = a.sameChange(target, false)
	}
	wc := a.snapshot.Working()
	if !a.removeWarning(wc.ID != "" && !wc.Immutable, "Working-copy change is unavailable or immutable") {
		return
	}
	check = all(check, func() error {
		now, err := a.lookup("@")
		if err != nil || now.ID != wc.ID || now.Immutable {
			return stale
		}
		return nil
	})
	choose := func(soft bool) {
		mode, detail := "Hard", "Replace working-copy files with the selected revision's contents."
		if soft {
			mode, detail = "Soft", "Keep current file contents as changes on top of the selected revision."
		}
		a.confirmRows(mode+" reset working copy?", mode+" reset", func() {
			steps := jj.ResetWorkingCopy(target.ID, wc.ID, soft)
			a.execute(false, true, check, nil, nil, "", steps[0], steps[1:]...)
		}, revisionDetail("Onto:", target), item{title: detail + " Bookmarks and tags stay unchanged. The previous working-copy change is preserved."})
	}
	a.openOverlayMenu("Reset working copy onto selected revision", []item{
		{title: "Abort", pick: func() {}},
		{title: "Soft — keep current files", pick: func() { choose(true) }},
		{title: "Hard — replace current files", pick: func() { choose(false) }},
	})
}
