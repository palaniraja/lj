package jj

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestWorkspace(t *testing.T) {
	for _, name := range []string{"jj", "git"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " unavailable")
		}
	}
	v, err := exec.Command("jj", "--version").Output()
	if err != nil || !supported(string(v)) {
		t.Skip("requires jj " + MinVersion)
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "jj.toml"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	if err := os.WriteFile(filepath.Join(dir, "jj.toml"), []byte("[user]\nname = 'Test Author'\nemail = 'test@example.invalid'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := func(bin string, args ...string) {
		t.Helper()
		c := exec.Command(bin, args...)
		c.Dir = dir
		if out, e := c.CombinedOutput(); e != nil {
			t.Fatalf("%s %v: %v\n%s", bin, args, e, out)
		}
	}
	cmd("git", "init", "--bare", "origin.git")
	cmd("git", "init", "--bare", "other.git")
	cmd("jj", "git", "init", "work")
	r, e := Open(filepath.Join(dir, "work"))
	if e != nil {
		t.Fatal(e)
	}
	if !strings.HasSuffix(r.Root, "/work") {
		t.Fatal("unexpected workspace root")
	}
	run := func(args ...string) Result {
		t.Helper()
		res := r.JJ(false, false, args...)
		if res.Err != nil {
			t.Fatalf("%q: %v: %s", args, res.Err, res.Stderr)
		}
		return res
	}
	read := func() Snapshot {
		t.Helper()
		s, results, e := r.Snapshot()
		if e != nil {
			for _, r := range results {
				if r.Err != nil {
					t.Log(r.Stderr)
				}
			}
			t.Fatal(e)
		}
		return s
	}
	t.Run("workspace management", func(t *testing.T) {
		before := r.CurrentOperation().Stdout
		rows, err := DecodeWorkspaces(r.Workspaces())
		if err != nil || len(rows) != 1 || !rows[0].Current || rows[0].Root != r.Root {
			t.Fatalf("initial workspaces: %+v, %v", rows, err)
		}
		if r.CurrentOperation().Stdout != before {
			t.Fatal("listing workspaces changed repository state")
		}
		destination := filepath.Join(dir, "feature space")
		run("workspace", "add", "--", destination)
		rows = read().Workspaces
		if len(rows) != 2 {
			t.Fatalf("workspaces after add: %+v", rows)
		}
		other := r
		other.Root = destination
		destination, err = filepath.EvalSymlinks(destination)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, _, err := other.Snapshot()
		if err != nil || snapshot.Working().ID == "" {
			t.Fatalf("load other workspace: %v", err)
		}
		found := false
		for _, row := range snapshot.Workspaces {
			if row.Name == "feature space" && row.Current && row.Root == destination && row.ID == snapshot.Working().ID {
				found = true
			}
		}
		if !found {
			t.Fatalf("workspace list did not identify the switched workspace: rows=%+v working=%+v", snapshot.Workspaces, snapshot.Working())
		}
		run("workspace", "forget", "--", "feature space")
		if _, err := os.Stat(destination); err != nil {
			t.Fatal("forget removed the workspace directory")
		}
		rows, err = DecodeWorkspaces(r.Workspaces())
		if err != nil || len(rows) != 1 || !rows[0].Current {
			t.Fatalf("workspaces after forget: %+v, %v", rows, err)
		}
		cleanup := filepath.Join(dir, "cleanup")
		run("workspace", "add", "--", cleanup)
		if err := os.WriteFile(filepath.Join(cleanup, "pending.txt"), []byte("keep in history\n"), 0600); err != nil {
			t.Fatal(err)
		}
		run("workspace", "remove", "--", "cleanup")
		if _, err := os.Stat(cleanup); !os.IsNotExist(err) {
			t.Fatalf("workspace directory remains after remove: %v", err)
		}
		rows, err = DecodeWorkspaces(r.Workspaces())
		if err != nil || len(rows) != 1 || !rows[0].Current {
			t.Fatalf("workspaces after remove: %+v, %v", rows, err)
		}
		if result := r.JJ(false, false, "workspace", "remove", "--", rows[0].Name); result.Err == nil {
			t.Fatal("JJ allowed removing the main workspace")
		}
	})
	run("git", "remote", "add", "origin", filepath.Join(dir, "origin.git"))
	run("git", "remote", "add", "other", filepath.Join(dir, "other.git"))
	remoteDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	remoteURL := filepath.Join(remoteDir, "remote with spaces.git")
	run(AddRemote("temporary", remoteURL)...)
	if got := read().RemoteURLs["temporary"]; got != remoteURL {
		t.Fatalf("remote URL = %q, want %q", got, remoteURL)
	}
	run(SetRemoteURL("temporary", filepath.Join(dir, "other.git"))...)
	run(RenameRemote("temporary", "renamed")...)
	if got := read().RemoteURLs["renamed"]; got != filepath.Join(remoteDir, "other.git") {
		t.Fatalf("edited remote URL = %q", got)
	}
	run(RemoveRemote("renamed")...)
	if _, exists := read().RemoteURLs["renamed"]; exists {
		t.Fatal("deleted remote still present")
	}
	if e := os.WriteFile(filepath.Join(r.Root, "file"), []byte("first\n"), 0600); e != nil {
		t.Fatal(e)
	}
	run("describe", "-m", "first\n\nExisting body")
	for _, result := range []Result{r.history("@"), r.RefHistory(read().Working().ID)} {
		if !strings.Contains(result.Args[len(result.Args)-1], "format_timestamp(timestamp)") {
			t.Fatal("shared timestamp alias must follow history-specific config flags")
		}
		rows, err := DecodeHistory(result)
		if err != nil || len(rows) == 0 {
			t.Fatalf("native history failed: %v", err)
		}
	}
	original := read().Working()
	beforeLogs := run("--ignore-working-copy", "--at-op=@", "op", "log", "--no-graph", "--limit", "1", "-T", "id").Stdout
	operations, decodeErr := DecodeOperations(r.OperationLog())
	if decodeErr != nil || len(operations) == 0 || !operations[0].Current || operations[0].ID != beforeLogs || operations[0].Workspace != "default@" {
		t.Fatalf("operation metadata: %+v (%v)", operations, decodeErr)
	}
	if strings.Contains(Clean(operations[0].Label), "lasted") {
		t.Fatal("operation log should show age without execution duration")
	}
	if current := r.CurrentOperation(); current.Err != nil || current.Stdout != beforeLogs {
		t.Fatal("current operation lookup changed identity")
	}
	limited := r
	limited.HistoryLimit = 1
	for _, result := range []Result{limited.OperationLog(), limited.EvolutionLog(original.ID)} {
		if result.Err != nil || !strings.Contains(result.Stdout, "\x1b[") {
			t.Fatalf("native history failed or lost colors: %v: %s", result.Err, result.Stderr)
		}
		if !strings.Contains(Clean(result.Stdout), "first") && !strings.Contains(Clean(result.Stdout), "describe commit") {
			t.Fatalf("native history missing description: %q", Clean(result.Stdout))
		}
		if !strings.Contains(strings.Join(result.Args, " "), "--limit 1") {
			t.Fatalf("history limit missing: %v", result.Args)
		}
	}
	if after := run("--ignore-working-copy", "--at-op=@", "op", "log", "--no-graph", "--limit", "1", "-T", "id").Stdout; after != beforeLogs {
		t.Fatal("history reads created a repository operation")
	}
	summary := r.ShowSummary(original.ID)
	if summary.Err != nil {
		t.Fatalf("native summary: %v: %s", summary.Err, summary.Stderr)
	}
	for _, unit := range []string{" second", " minute", " hour", " day", " week", " month", " year"} {
		if strings.Contains(Clean(summary.Stdout), unit) {
			t.Fatalf("summary contains unabbreviated timestamp: %q", Clean(summary.Stdout))
		}
	}
	plainSummary := regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(summary.Stdout, "")
	for _, want := range []string{"Commit ID: " + original.ID, "Change ID: " + original.Change, "Test Author", "Existing body", "A file"} {
		if !strings.Contains(plainSummary, want) {
			t.Fatalf("native summary missing %q: %q", want, plainSummary)
		}
	}
	for _, prefix := range []string{original.IDPrefix, original.ChangePrefix} {
		if prefix == "" || !strings.Contains(summary.Stdout, prefix+"\x1b[") {
			t.Fatalf("native summary missing styled unique prefix %q: %q", prefix, summary.Stdout)
		}
	}
	run("describe", "-m", "temporary operation")
	temporary := r.CurrentOperation().Stdout
	run("undo")
	if got, _, err := r.Description("@"); err != nil || !strings.Contains(got, "Existing body") {
		t.Fatalf("undo did not restore previous description: %q (%v)", got, err)
	}
	run("op", "restore", temporary)
	if got, _, err := r.Description("@"); err != nil || strings.TrimSpace(got) != "temporary operation" {
		t.Fatalf("restore did not restore selected operation: %q (%v)", got, err)
	}
	run("op", "restore", beforeLogs)
	for _, filter := range [][2]string{{"Path", "file"}, {"Author", "TEST AUTHOR"}, {"Commit Contains", "FIRST"}, {"Commit Contains", original.ID[4:16]}, {"Commit Contains", original.Change[3:14]}, {"Commit Contains", "TEST AUTHOR"}, {"Commit Contains Changes", "FIRST"}} {
		rows, err := DecodeHistory(r.FilterHistory("", filter[0], filter[1]))
		if err != nil || len(rows) == 0 || rows[0].ID != original.ID {
			t.Fatalf("%s filter missed working change: %d rows (%v)", filter[0], len(rows), err)
		}
	}
	if rows, err := DecodeHistory(r.FilterHistory(original.ID, "Path", "missing")); err != nil || len(rows) != 0 {
		t.Fatalf("unmatched path: %d rows (%v)", len(rows), err)
	}
	if !strings.Contains(Clean(original.GraphHeader), "@") || !strings.Contains(Clean(original.GraphDetail), "first") {
		t.Fatalf("missing native graph for working copy: %q / %q", original.GraphHeader, original.GraphDetail)
	}
	if header := Clean(original.GraphHeader); !strings.Contains(header, " ta ") || strings.Contains(header, "Test Author") || original.Author != "Test Author" {
		t.Fatalf("graph must use initials without changing author metadata: %q, author=%q", header, original.Author)
	}
	message, _, err := r.Description(original.ID)
	if err != nil || message != "first\n\nExisting body" {
		t.Fatalf("full description = %q, err = %v", message, err)
	}
	updated := "first\n\nUpdated body"
	run("describe", "--message="+updated, original.ID)
	first := read().Working()
	message, _, err = r.Description(first.ID)
	if err != nil || message != updated || first.Change != original.Change || first.ID == original.ID {
		t.Fatalf("reworded description = %q, err = %v; expected the same change with a new commit ID", message, err)
	}
	if first.IDPrefix == "" || first.ChangePrefix == "" || first.Description != "first" {
		t.Fatal(first)
	}
	run(CreateBookmark("sample/one", first.ID)...)
	run(CreateTag("v1", first.ID)...)
	run(append(Push("tag", "v1", "origin"), "--dry-run")...)
	run(Push("tag", "v1", "origin")...)
	run(Push("bookmark", "sample/one", "origin")...)
	cmd("git", "--git-dir=origin.git", "show-ref", "--verify", "refs/tags/v1")
	cmd("git", "--git-dir=origin.git", "show-ref", "--verify", "refs/heads/sample/one")
	if out, _ := exec.Command("git", "--git-dir="+filepath.Join(dir, "other.git"), "show-ref").Output(); len(out) > 0 {
		t.Fatal("second remote was modified")
	}
	s := read()
	var remote Ref
	for _, ref := range s.Bookmarks {
		if ref.Name == "sample/one" && ref.Remote == "origin" {
			remote = ref
		}
	}
	if remote.Target != first.ID || !remote.Tracked || len(s.Tags) < 1 {
		t.Fatalf("refs: %+v, %+v", s.Bookmarks, s.Tags)
	}
	run("new", "-m", "advance local bookmark")
	run("bookmark", "set", "sample/one", "-r", "@")
	s = read()
	upstreams, result := r.UpstreamDistances()
	if result.Err != nil || len(upstreams) != 1 || upstreams[0].Name != "sample/one" || upstreams[0].Remote != "origin" {
		t.Fatalf("upstream counts = %+v (error: %v, output: %s)", upstreams, result.Err, result.Stderr)
	}
	for i, want := range []int{2, 0} {
		count := [2][2]*int{upstreams[0].Ahead, upstreams[0].Behind}[i]
		if count[0] == nil || *count[0] != want || count[1] == nil || *count[1] != want {
			t.Fatalf("upstream count %d = %+v, want exact %d", i, count, want)
		}
	}
	localDistances, result := r.BookmarkDistances(s.Working().ID, false)
	if _, ok := localDistances[first.ID]; result.Err != nil || ok {
		t.Fatalf("local distances include a remote-only target: %t (error: %v)", ok, result.Err)
	}
	remoteDistances, result := r.BookmarkDistances(s.Working().ID, true)
	if d, ok := remoteDistances[first.ID]; result.Err != nil || !ok || d.Behind != 1 || d.Ahead != 0 {
		t.Fatalf("remote distance = %+v, found = %t, error = %v", d, ok, result.Err)
	}
	run("undo")
	run("undo")
	run(TrackBookmark(remote)...)
	remote.Tracked = false
	run(TrackBookmark(remote)...)
	run(Fetch("origin")...)
	for _, verb := range []string{"delete", "forget"} {
		run(CreateBookmark("remove-one", first.ID)...)
		run(CreateBookmark("remove-two", first.ID)...)
		run("bookmark", verb, "--", Exact("remove-one"))
		found := false
		for _, ref := range read().Bookmarks {
			if ref.Name == "remove-one" && ref.Remote == "" {
				t.Fatalf("bookmark %s did not remove its target", verb)
			}
			found = found || ref.Name == "remove-two" && ref.Remote == ""
		}
		if !found {
			t.Fatalf("bookmark %s removed an unrelated bookmark", verb)
		}
		run("bookmark", "forget", "--", Exact("remove-two"))
	}
	run(CreateBookmark("local", first.ID)...)
	run(RenameBookmark("local", "renamed")...)
	run("new", "-m", "second")
	run("new", "-m", "third")
	latest := read()
	localDistances, result = r.BookmarkDistances(latest.Working().ID, false)
	distance, ok := localDistances[first.ID]
	if result.Err != nil || !ok || distance.Ahead != 0 || distance.Behind != 2 {
		t.Fatalf("expected bookmark 2 behind empty @, got %+v", distance)
	}
	wc := latest.Working()
	sparse, err := DecodeHistory(r.history("@ | commit_id(" + first.ID + ")"))
	if err != nil || len(sparse) != 2 || sparse[0].ID != wc.ID || sparse[1].ID != first.ID {
		t.Fatalf("elided revisions must not become selectable: %d rows (error: %v)", len(sparse), err)
	}
	ancestors, err := DecodeHistory(r.RefHistory(first.ID))
	if err != nil || len(ancestors) == 0 || ancestors[0].ID != first.ID {
		t.Fatalf("history must start at the bookmark target: %+v (%v)", ancestors, err)
	}
	for _, c := range ancestors {
		if c.ID == wc.ID || c.Description == "second" || c.Description == "third" {
			t.Fatalf("bookmark history includes a newer revision: %+v", c)
		}
	}
	if len(wc.Parents) != 1 {
		t.Fatal(wc)
	}
	run(Tug("renamed", wc.Parents[0])...)
	if res := r.JJ(false, false, Tug("renamed", first.ID)...); res.Err == nil || !strings.Contains(res.Stderr, "--allow-backwards") {
		t.Fatalf("expected backwards tug rejection with confirmation hint: %+v", res)
	}
	run(TugBackwards("renamed", first.ID)...)
	moved, err := DecodeRefs(r.Refs("bookmark"))
	if err != nil || !slices.ContainsFunc(moved, func(ref Ref) bool { return ref.Name == "renamed" && ref.Target == first.ID }) {
		t.Fatalf("confirmed backwards move failed: %+v, %v", moved, err)
	}
	run(Tug("renamed", wc.Parents[0])...)
	if res := r.JJ(false, false, CreateTag("v1", wc.ID)...); res.Err == nil {
		t.Fatal("existing tag was moved")
	}
	cmd("git", "--git-dir=origin.git", "update-ref", "refs/tags/collision", first.ID)
	run(CreateTag("collision", wc.ID)...)
	if res := r.JJ(false, false, Push("tag", "collision", "origin")...); res.Err == nil {
		t.Fatal("remote tag conflict was overwritten")
	}
	run("tag", "delete", "collision")
	if e := os.WriteFile(filepath.Join(r.Root, "file"), []byte("third\n"), 0600); e != nil {
		t.Fatal(e)
	}
	wc = read().Working()
	run("squash", "--revision", wc.ID, "--message", "combined")
	parent, e := Lookup(r.Changes("@-"))
	if e != nil || parent.Description != "combined" {
		t.Fatal(parent, e)
	}
	if len(parent.Parents) != 1 {
		t.Fatal(parent.Parents)
	}
	expected := parent.Parents[0]
	run("abandon", "--retain-bookmarks", parent.ID)
	last := read()
	for _, ref := range last.Bookmarks {
		if ref.Remote == "" && ref.Name == "renamed" && ref.Target == expected {
			verifyEmptyWorkingCopy(t, r, run)
			verifyResetWorkingCopy(t, r, run)
			verifyPartialCommit(t, r, run)
			verifyRevisionFiles(t, r, run)
			verifyAbsorb(t, r, run)
			for range DefaultHistoryLimit {
				run("new", "-m", "history entry")
			}
			for _, limit := range []int{100, 3} {
				if limit != 100 {
					r.HistoryLimit = limit
				}
				long := read()
				if len(long.Changes) != limit || long.Working().ID == "" {
					t.Fatalf("Changes has %d rows; want %d including @", len(long.Changes), limit)
				}
				target := long.Working().Parents[0]
				history, err := DecodeHistory(r.RefHistory(target))
				if err != nil || len(history) != limit || history[0].ID != target {
					t.Fatalf("bookmark history has %d rows; want %d starting at the target (error: %v)", len(history), limit, err)
				}
			}
			return
		}
	}
	t.Fatalf("dropping change did not move bookmark to expected parent %s; dropped parents %v; refs %+v", expected, parent.Parents, last.Bookmarks)
}

func TestInheritedConflictFiles(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("jj", append([]string{"--config=user.name=Test", "--config=user.email=test@example.invalid"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("jj %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	write := func(value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "conflict.txt"), []byte(value+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run("git", "init", ".")
	write("base")
	run("bookmark", "create", "base")
	run("new", "base")
	write("left")
	run("bookmark", "create", "left")
	run("new", "base")
	write("right")
	run("bookmark", "create", "right")
	run("new", "left", "right")
	run("new")
	runner, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range []Result{runner.Files("@"), runner.Files("@-"), runner.TreeFiles("@")} {
		files, err := DecodeFiles(result)
		if err != nil || len(files) != 1 || files[0].Path != "conflict.txt" || files[0].Status != "!" {
			t.Fatalf("inherited conflict files: %+v (%v)", files, err)
		}
		preview := runner.Read(FileDiff("@", files[0])...)
		if preview.Err != nil || !strings.Contains(preview.Stdout, "<<<<<<<") {
			t.Fatalf("conflict contents missing: %s (%v)", preview.Stdout, preview.Err)
		}
	}
	snapshot, _, err := runner.Snapshot()
	if err != nil || len(snapshot.Files) != 1 || snapshot.Files[0].Status != "!" {
		t.Fatalf("working conflict snapshot: %+v (%v)", snapshot.Files, err)
	}
}

func TestStaleWorkspaceSnapshot(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("jj", append([]string{"--config=user.name=Test", "--config=user.email=test@example.invalid"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("jj %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	run("git", "init", ".")
	destination := filepath.Join(dir, "other")
	run("workspace", "add", destination)
	id := strings.TrimSpace(run("--ignore-working-copy", "-R", destination, "log", "--no-graph", "-r", "@", "-T", "commit_id"))
	if err := os.WriteFile(filepath.Join(dir, "changed.txt"), []byte("new base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("describe", "-m", "new base")
	run("rebase", "-r", id, "-d", "@")
	runner, err := Open(destination)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, _, err := runner.Snapshot()
	if err == nil || !snapshot.Stale || len(snapshot.Workspaces) != 2 || len(snapshot.Files) != 0 {
		t.Fatalf("stale snapshot: %+v (%v)", snapshot, err)
	}
	if result := runner.JJ(false, false, "workspace", "update-stale"); result.Err != nil {
		t.Fatal(result.Stderr)
	}
	snapshot, _, err = runner.Snapshot()
	if err != nil || snapshot.Stale || snapshot.Working().ID == "" {
		t.Fatalf("updated snapshot: %+v (%v)", snapshot, err)
	}
	if data, err := os.ReadFile(filepath.Join(destination, "changed.txt")); err != nil || string(data) != "new base\n" {
		t.Fatalf("recovered workspace files: %q (%v)", data, err)
	}
}

func TestRebaseWorkingCopyBranch(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("jj", append([]string{"--config=user.name=Test", "--config=user.email=test@example.invalid", "--color=never"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("jj %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("git", "init", ".")
	run("describe", "-m", "base")
	run("bookmark", "create", "base")
	run("new", "-m", "fetched tip")
	run("bookmark", "create", "main")
	run("new", "base", "-m", "local ancestor")
	run("bookmark", "create", "local")
	ancestor := run("log", "--no-graph", "-r", "local", "-T", "commit_id")
	run("new", "-m", "working")
	if err := os.WriteFile(filepath.Join(dir, "work.txt"), []byte("keep my work\n"), 0600); err != nil {
		t.Fatal(err)
	}
	working := run("log", "--no-graph", "-r", "@", "-T", "commit_id")
	destination := run("log", "--no-graph", "-r", "main", "-T", "commit_id")
	preview := run("log", "--no-graph", "-r", "descendants(roots("+destination+".."+working+"))", "-T", "commit_id ++ '\n'")
	if !strings.Contains(preview, ancestor) || !strings.Contains(preview, working) || strings.Contains(preview, destination) {
		t.Fatalf("branch preview must include local ancestor and @ only: %s", preview)
	}
	run(Rebase(working, destination)...)
	if got := run("log", "--no-graph", "-r", "local-", "-T", "commit_id"); got != destination {
		t.Fatalf("local branch parent = %s, want %s", got, destination)
	}
	if got := run("log", "--no-graph", "-r", "local", "-T", "commit_id"); got == ancestor {
		t.Fatal("local commit was left behind instead of rebased")
	}
	if got := run("log", "--no-graph", "-r", "@-", "-T", "bookmarks"); got != "local" {
		t.Fatalf("working copy is not above local commit: %s", got)
	}
	if contents, err := os.ReadFile(filepath.Join(dir, "work.txt")); err != nil || string(contents) != "keep my work\n" {
		t.Fatalf("working changes not preserved: %q, %v", contents, err)
	}
}

func TestSnapshotWithConflictedBookmark(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("jj", append([]string{"--config=user.name=Test", "--config=user.email=test@example.invalid", "--color=never"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("jj %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("git", "init", ".")
	run("new", "-m", "base")
	run("bookmark", "create", "main")
	run("new", "-m", "left")
	left := run("log", "--no-graph", "-r", "@", "-T", "commit_id")
	run("new", "main", "-m", "right")
	right := run("log", "--no-graph", "-r", "@", "-T", "commit_id")
	operation := run("op", "log", "--no-graph", "--limit", "1", "-T", "id")
	run("bookmark", "set", "main", "-r", left)
	run("--at-op", operation, "bookmark", "set", "main", "-r", right)
	run("status")
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, _, err := r.Snapshot()
	if err != nil {
		t.Fatalf("snapshot must support conflicted bookmarks: %v", err)
	}
	for _, ref := range snapshot.Bookmarks {
		if ref.Name == "main" && ref.Remote == "" {
			if !ref.Conflict || ref.Target != "" || !ref.CommittedAt.IsZero() {
				t.Fatalf("expected conflicted bookmark without a normal target: %+v", ref)
			}
			return
		}
	}
	t.Fatal("conflicted main bookmark missing from snapshot")
}

func TestBookmarkGraphDivergence(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("jj", append([]string{"--config=user.name=Test", "--config=user.email=test@example.invalid"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("jj %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	run("git", "init", ".")
	run("describe", "-m", "base")
	run("bookmark", "create", "base")
	run("new", "-m", "left gap")
	run("new", "-m", "left tip")
	run("bookmark", "create", "left")
	run("new", "base", "-m", "right gap")
	run("new", "-m", "right tip")
	run("bookmark", "create", "right")
	run("new", "-m", "working gap")
	run("new", "-m", "working tip")
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := DecodeBookmarkGraph(r.BookmarkGraph())
	if err != nil {
		t.Fatal(err)
	}
	found := make(map[string]bool)
	workingLink := false
	for _, row := range rows {
		for _, name := range row.Bookmarks {
			found[name] = true
		}
		if strings.Contains(row.GraphDetail, "(elided revisions)") {
			t.Fatal("bookmark graph must use native indirect edges instead of elision nodes")
		}
		if row.Working {
			workingLink = strings.ContainsAny(Clean(row.GraphDetail), "╷┊|:")
		}
		if strings.Contains(row.Description, "gap") {
			t.Fatal("intermediate commits must be collapsed")
		}
	}
	if !found["left"] || !found["right"] || !found["base"] || !workingLink {
		t.Fatalf("missing divergent bookmarks or working-copy connector: %+v", rows)
	}
}

func verifyRevisionFiles(t *testing.T, r Runner, run func(...string) Result) {
	t.Helper()
	for _, name := range []string{"split-one", "split-two"} {
		if err := os.WriteFile(filepath.Join(r.Root, name), []byte(name+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run("commit", "-m", "two selected paths", "--", "split-one", "split-two")
	run(append([]string{`--config=ui.editor="true"`}, SplitFiles("@-", []string{"split-one"})...)...)
	assertDiff := func(rev, path string) {
		t.Helper()
		rows, err := DecodeFiles(r.Files(rev))
		if err != nil || len(rows) != 1 || rows[0].Path != path {
			t.Fatalf("%s: expected only %s, got %+v (%v)", rev, path, rows, err)
		}
		result := r.ReadColor(append([]string{`--config=colors."diff token".underline=false`}, FileDiff(rev, rows[0])...)...)
		if result.Err != nil || !strings.Contains(Clean(result.Stdout), path) {
			t.Fatalf("file preview failed: %v: %s", result.Err, result.Stderr)
		}
		if regexp.MustCompile(`\x1b\[4[;m]`).MatchString(result.Stdout) {
			t.Fatal("file preview reintroduced underline styling")
		}
		check := r.ReadColor(`--config=colors."diff token".underline=false`, "config", "get", `colors."diff token".underline`)
		if check.Err != nil || strings.TrimSpace(check.Stdout) != "false" {
			t.Fatalf("shared time config lost diff override: %q (%v)", check.Stdout, check.Err)
		}
	}
	assertDiff("@--", "split-one")
	assertDiff("@-", "split-two")
	run(MoveFiles("@-", "@", []string{"split-two"})...)
	rows, err := DecodeFiles(r.Files("@-"))
	if err != nil || len(rows) != 0 {
		t.Fatalf("source should remain empty: %+v (%v)", rows, err)
	}
	rows, err = DecodeFiles(r.TreeFiles("@--"))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range rows {
		found = found || row.Path == "split-one"
	}
	if !found {
		t.Fatal("revision tree omitted split-one")
	}
	if err := os.WriteFile(filepath.Join(r.Root, "split-one"), []byte("edited\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run(RestoreFiles("@--", "@", []string{"split-one"})...)
	if got := run(ShowFile("@", "split-one")...).Stdout; got != "split-one\n" {
		t.Fatalf("restored content = %q", got)
	}
	if got := run(ShowFile("@", "split-two")...).Stdout; got != "split-two\n" {
		t.Fatalf("moved content = %q", got)
	}
}

func verifyAbsorb(t *testing.T, r Runner, run func(...string) Result) {
	t.Helper()
	if AbsorbFiles(nil) != nil {
		t.Fatal("empty selection must not absorb everything")
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(r.Root, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const selected = `fix [*] "name"`
	run("new", "-m", "first")
	write(selected, "one\nseparator\n")
	write("other", "original\n")
	run("new", "-m", "second")
	write(selected, "one\nseparator\ntwo\n")
	run("new")
	write(selected, "ONE\nseparator\nTWO\n")
	write("other", "unmarked\n")
	write("fresh", "no ancestor\n")
	result := run(AbsorbFiles([]string{selected, "fresh"})...)
	if !strings.Contains(result.Stderr, "\x1b[") {
		t.Fatalf("absorb missing revision colors: %q", result.Stderr)
	}
	for rev, want := range map[string]string{"@--": "ONE\nseparator\n", "@-": "ONE\nseparator\nTWO\n"} {
		if got := run(ShowFile(rev, selected)...).Stdout; got != want {
			t.Fatalf("%s: got %q, want %q", rev, got, want)
		}
	}
	rows, err := DecodeFiles(r.Files("@"))
	if err != nil || len(rows) != 2 || rows[0].Path != "fresh" || rows[1].Path != "other" {
		t.Fatalf("expected unmatched and unmarked edits in @: %+v (%v)", rows, err)
	}
}

func verifyPartialCommit(t *testing.T, r Runner, run func(...string) Result) {
	t.Helper()
	selected := `-odd [*] "name"`
	for _, name := range []string{selected, "unmarked"} {
		if err := os.WriteFile(filepath.Join(r.Root, name), []byte("sample\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run("status")
	if args := CommitFiles("", nil); args != nil {
		t.Fatalf("empty selection can commit everything: %q", args)
	}
	run(CommitFiles("selected only", []string{selected})...)
	for rev, want := range map[string]string{"@-": selected, "@": "unmarked"} {
		rows, err := decode[File](r.Files(rev))
		if err != nil || len(rows) != 1 || rows[0].Path != want {
			t.Fatalf("%s: wanted %q, got %+v (%v)", rev, want, rows, err)
		}
	}
	path := filepath.Join(r.Root, selected)
	if err := os.WriteFile(path, []byte("edited\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(r.Root, "dir"), 0700); err != nil {
		t.Fatal(err)
	}
	added := "dir/added"
	if err := os.WriteFile(filepath.Join(r.Root, added), []byte("temp\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run(DiscardFiles("@", []string{selected, added})...)
	if _, err := os.Stat(filepath.Join(r.Root, added)); !os.IsNotExist(err) {
		t.Fatalf("discard did not remove the selected added file: %v", err)
	}
	if content, err := os.ReadFile(path); err != nil || string(content) != "sample\n" {
		t.Fatalf("discard did not restore the parent version: %q (%v)", content, err)
	}
	rows, err := DecodeFiles(r.Files("@"))
	if err != nil || len(rows) != 1 || rows[0].Path != "unmarked" {
		t.Fatalf("discard touched other changes: %+v (%v)", rows, err)
	}
	if args := AmendFiles("@", "@-", nil); args != nil {
		t.Fatal("empty amend selection must not amend everything")
	}
	if err := os.WriteFile(path, []byte("amended\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run(AmendFiles("@", "@-", []string{selected})...)
	message, _, err := r.Description("@-")
	if err != nil || message != "selected only" {
		t.Fatalf("amend changed parent description: %q (%v)", message, err)
	}
	amended := r.JJ(true, false, ShowFile("@-", selected)...)
	if amended.Err != nil || amended.Stdout != "amended\n" {
		t.Fatal("marked file was not amended into parent")
	}
	remaining, err := DecodeFiles(r.Files("@"))
	if err != nil || len(remaining) != 1 || remaining[0].Path != "unmarked" {
		t.Fatalf("amend touched unmarked changes: %+v (%v)", remaining, err)
	}
	run(DiscardFiles("@", rows[0].Paths())...)
	if _, err := os.Stat(filepath.Join(r.Root, "unmarked")); !os.IsNotExist(err) {
		t.Fatalf("discard did not remove a newly added file: %v", err)
	}
}

func verifyResetWorkingCopy(t *testing.T, r Runner, run func(...string) Result) {
	t.Helper()
	run("new", "root()")
	path := filepath.Join(r.Root, "reset-file")
	if err := os.WriteFile(path, []byte("target\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("describe", "-m", "reset target")
	target, err := Lookup(r.Changes("@"))
	if err != nil {
		t.Fatal(err)
	}
	run("bookmark", "create", "reset-kept", "-r", target.ID)
	run("new", target.ID)
	if err := os.WriteFile(path, []byte("current\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("describe", "-m", "preserved working copy")
	previous, err := Lookup(r.Changes("@"))
	if err != nil {
		t.Fatal(err)
	}
	run("bookmark", "create", "reset-previous", "-r", previous.ID)
	refs := run("bookmark", "list", "-T", `name ++ ":" ++ normal_target.commit_id() ++ "\n"`).Stdout
	for _, soft := range []bool{true, false} {
		for _, args := range ResetWorkingCopy(target.ID, previous.ID, soft) {
			run(args...)
		}
		current, err := Lookup(r.Changes("@"))
		if err != nil || len(current.Parents) != 1 || current.Parents[0] != target.ID {
			t.Fatalf("soft=%v reset parents: %+v (%v)", soft, current, err)
		}
		want := "target\n"
		if soft {
			want = "current\n"
		}
		if content, err := os.ReadFile(path); err != nil || string(content) != want {
			t.Fatalf("soft=%v reset file: %q (%v)", soft, content, err)
		}
		if run("bookmark", "list", "-T", `name ++ ":" ++ normal_target.commit_id() ++ "\n"`).Stdout != refs {
			t.Fatal("reset moved bookmarks")
		}
		if result := r.Read(ShowFile(previous.ID, "reset-file")...); result.Err != nil || result.Stdout != "current\n" {
			t.Fatal("reset lost previous working-copy content")
		}
	}
	run("new", "root()")
}

func verifyEmptyWorkingCopy(t *testing.T, r Runner, run func(...string) Result) {
	t.Helper()
	makefile, err := filepath.Abs("../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	versionDirty := func() bool {
		t.Helper()
		cmd := exec.Command("make", "-f", makefile, "-n", "build")
		cmd.Dir = r.Root
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("version check: %v: %s", err, output)
		}
		return strings.Contains(string(output), "-dirty")
	}
	run("new", "root()")
	run("bookmark", "create", "empty-base", "-r", "@")
	base, err := Lookup(r.Changes("@"))
	if err != nil {
		t.Fatal(err)
	}
	run("new")
	if versionDirty() {
		t.Fatal("empty working copy marks version dirty")
	}
	checkDistance := func(want int) {
		t.Helper()
		wc, err := Lookup(r.Changes("@"))
		if err != nil {
			t.Fatal(err)
		}
		distances, result := r.BookmarkDistances(wc.ID, false)
		d, ok := distances[base.ID]
		if result.Err != nil || !ok || d.Behind != want || d.Ahead != 0 {
			t.Fatalf("empty working-copy distance: %+v, want behind=%d (%v)", d, want, result.Err)
		}
	}
	checkDistance(0)
	run("bookmark", "create", "empty-self", "-r", "@")
	wc, err := Lookup(r.Changes("@"))
	if err != nil {
		t.Fatal(err)
	}
	distances, result := r.BookmarkDistances(wc.ID, false)
	if d := distances[wc.ID]; result.Err != nil || d.Ahead != 0 || d.Behind != 0 {
		t.Fatalf("bookmark at empty @ moved ahead: %+v (%v)", d, result.Err)
	}
	if err := os.WriteFile(filepath.Join(r.Root, "dirty-test"), []byte("changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if !versionDirty() {
		t.Fatal("modified working copy does not mark version dirty")
	}
	checkDistance(1)
	run("new")
	if versionDirty() {
		t.Fatal("new empty working copy marks version dirty after commit")
	}
	checkDistance(1)
	run("new", "root()")
}

func TestNativeFileEditors(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "jj.toml"))
	t.Setenv("JJ_EDITOR", "")
	if err := os.Unsetenv("JJ_EDITOR"); err != nil {
		t.Fatal(err)
	}
	raw := "[user]\nname = 'Test'\nemail = 'test@example.invalid'\n[ui]\neditor = ['sh', '-c', 'printf default > \"$1\"', 'editor']\nmerge-editor = ':ours'\n"
	if err := os.WriteFile(filepath.Join(dir, "jj.toml"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("jj", "git", "init", filepath.Join(dir, "repo"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("init: %v: %s", err, out)
	}
	r, err := Open(filepath.Join(dir, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		res := r.JJ(false, false, args...)
		if res.Err != nil {
			t.Fatalf("jj %v: %v: %s", args, res.Err, res.Stderr)
		}
	}
	name := "-space \"quote\".txt"
	file := filepath.Join(r.Root, name)
	if err := os.WriteFile(file, []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		editor any
		want   string
	}{
		{nil, "default"},
		{`sh -c 'printf quoted > "$1"' editor`, "quoted"},
		{[]any{"sh", "-c", `printf array > "$1"`, "editor"}, "array"},
		{map[string]any{"command": []any{"sh", "-c", `printf '%s' "$LJ_EDITOR_TEST" > "$1"`, "editor"}, "env": map[string]any{"LJ_EDITOR_TEST": "environment"}}, "environment"},
	} {
		run(EditFile("@", name, false, tt.editor)...)
		body, err := os.ReadFile(file)
		if err != nil || string(body) != tt.want {
			t.Fatalf("editor %v: %q, %v", tt.editor, body, err)
		}
	}
	run("bookmark", "create", "base")
	run("new", "base")
	if err := os.WriteFile(file, []byte("left\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("bookmark", "create", "left")
	run("new", "base")
	if err := os.WriteFile(file, []byte("right\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("bookmark", "create", "right")
	for _, editor := range []any{nil, ":theirs"} {
		run("new", "left", "right")
		run(EditFile("@", name, true, editor)...)
		files, err := DecodeFiles(r.TreeFiles("@"))
		if err != nil || len(files) != 1 || files[0].Status == "!" {
			t.Fatalf("merge did not resolve selected file: %+v, %v", files, err)
		}
	}
}

func TestFoldedHistoryGraph(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "config.toml"))
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[user]\nname='Test'\nemail='test@example.invalid'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("jj", "git", "init", filepath.Join(dir, "repo"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("init: %v: %s", err, out)
	}
	r, err := Open(filepath.Join(dir, "repo"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		t.Helper()
		result := r.JJ(false, false, args...)
		if result.Err != nil {
			t.Fatalf("jj %v: %s", args, result.Stderr)
		}
	}
	run("describe", "-m", "base")
	run("bookmark", "create", "base")
	run("new", "base", "-m", "sibling")
	run("bookmark", "create", "sibling")
	run("new", "base", "-m", "first")
	run("bookmark", "create", "inside-branch")
	for _, name := range []string{"second", "head"} {
		run("new", "-m", name)
	}
	all, err := DecodeHistory(r.history("::@ | sibling"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range all {
		if c.Description != "first" && c.Description != "second" {
			ids = append(ids, c.ID)
		}
	}
	result := r.HistoryGraph(ids)
	folded, err := DecodeHistory(result)
	if err != nil || len(folded) != len(ids) {
		t.Fatalf("folded graph: %+v, %v: %s", folded, err, result.Stderr)
	}
	for _, c := range folded {
		if c.GraphHeader == "" || c.Description == "first" || c.Description == "second" {
			t.Fatalf("incorrect folded row: %+v", c)
		}
	}
	expanded, err := DecodeHistory(r.HistoryGraph(func() []string {
		var ids []string
		for _, c := range all {
			ids = append(ids, c.ID)
		}
		return ids
	}()))
	if err != nil || len(expanded) != len(all) {
		t.Fatalf("expanded graph: %d rows, %v", len(expanded), err)
	}
}

func TestSnapshotDiagnosticProgress(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "jj-test")
	script := "#!/bin/sh\ncase \"$*\" in\n*status*) printf 'Warning: file exceeds snapshot limit\\nHint: increase limit\\n' >&2; exit 0;;\n*) printf 'Error: history unavailable\\n' >&2; exit 1;;\nesac\n"
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	runner := Runner{Root: dir, binary: binary}
	var reports []Snapshot
	snapshot, _, err := runner.Snapshot(func(s Snapshot) { reports = append(reports, s) })
	if err == nil || len(reports) != 2 {
		t.Fatalf("reports=%+v error=%v", reports, err)
	}
	if reports[0].SnapshotFailed || !strings.Contains(reports[0].Diagnostics, "snapshot limit") || !strings.Contains(reports[0].Diagnostics, "Hint:") {
		t.Fatal("warning was not reported before history query")
	}
	if !snapshot.SnapshotFailed || !strings.Contains(snapshot.Diagnostics, "history unavailable") {
		t.Fatalf("missing failure: %+v", snapshot)
	}
}

func TestRestorePathsInEarlierRevision(t *testing.T) {
	if _, err := exec.LookPath("jj"); err != nil {
		t.Skip("jj unavailable")
	}
	dir := t.TempDir()
	t.Setenv("JJ_CONFIG", filepath.Join(dir, "config.toml"))
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[user]\nname='Test'\nemail='test@example.invalid'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(dir, "repo")
	if out, err := exec.Command("jj", "git", "init", repo).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	r, err := Open(repo)
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) Result {
		t.Helper()
		result := r.JJ(false, false, args...)
		if result.Err != nil {
			t.Fatalf("%v: %s", args, result.Stderr)
		}
		return result
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, path), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	selected := "odd [*] file"
	write(selected, "base")
	write("other", "base")
	run("new", "-m", "destination")
	write(selected, "changed")
	write("other", "keep")
	write("added", "new")
	run("new", "-m", "descendant")
	run(DiscardFiles("@-", []string{selected, "added"})...)
	if got := run(ShowFile("@-", selected)...).Stdout; got != "base" {
		t.Fatalf("discarded content=%q", got)
	}
	if got := run(ShowFile("@-", "other")...).Stdout; got != "keep" {
		t.Fatal("discard changed another file")
	}
	files, err := DecodeFiles(r.TreeFiles("@-"))
	if err != nil || slices.ContainsFunc(files, func(f File) bool { return f.Path == "added" }) {
		t.Fatal("added file not discarded", err)
	}
	run(RestoreFiles("@--", "@-", []string{"other"})...)
	files, err = DecodeFiles(r.Files("@-"))
	if err != nil || len(files) != 0 {
		t.Fatalf("restored revision still has changes: %+v %v", files, err)
	}
	if got := run(ShowFile("@", "other")...).Stdout; got != "base" {
		t.Fatal("descendant not rebased onto restored content")
	}
}
