package jj

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const DefaultHistoryLimit = 100

const changeJSON = `json({"id" => commit_id, "change" => change_id, "idPrefix" => commit_id.shortest().prefix(), "changePrefix" => change_id.shortest().prefix(), "parents" => parents.map(|p| p.commit_id()), "description" => description.first_line(), "author" => author.name(), "email" => author.email(), "immutable" => immutable, "working" => current_working_copy, "conflict" => conflict, "bookmarks" => local_bookmarks.map(|b| b.name())})`
const changesTemplate = changeJSON + ` ++ "\n"`
const refsTemplate = `if(normal_target, json({"name" => name, "remote" => remote, "target" => normal_target.commit_id(), "change" => normal_target.change_id(), "idPrefix" => normal_target.commit_id().shortest().prefix(), "changePrefix" => normal_target.change_id().shortest().prefix(), "tracked" => tracked, "conflict" => conflict, "committedAt" => normal_target.committer().timestamp().format("%Y-%m-%dT%H:%M:%S%.3f%:z")}), json({"name" => name, "remote" => remote, "tracked" => tracked, "conflict" => conflict})) ++ "\n"`

type Change struct {
	ID, Change, IDPrefix, ChangePrefix, Description string
	Parents, Bookmarks                              []string
	Author, Email                                   string
	GraphHeader, GraphDetail                        string
	Immutable, Working, Conflict, Empty             bool
}
type Ref struct {
	Name, Remote, Target, Change, IDPrefix, ChangePrefix string
	Tracked, Conflict                                    bool
	CommittedAt                                          time.Time
}

func (r Ref) Revision() Change {
	return Change{ID: r.Target, Change: r.Change, IDPrefix: r.IDPrefix, ChangePrefix: r.ChangePrefix}
}

func (r Ref) Key() string { return r.Name + "\x00" + r.Remote }
func (r Ref) Display() string {
	if r.Remote != "" {
		return r.Name + "@" + r.Remote
	}
	return r.Name
}

type RefDistance struct {
	ID            string
	Ahead, Behind int
}

type Workspace struct {
	Name         string
	Root         string
	ID           string
	Change       string
	IDPrefix     string
	ChangePrefix string
	Description  string
	Current      bool
}

func (r Runner) Workspaces() Result {
	return r.Read("workspace", "list", "-T", `json({"Name" => name, "Root" => root, "ID" => target.commit_id(), "Change" => target.change_id(), "IDPrefix" => target.commit_id().shortest().prefix(), "ChangePrefix" => target.change_id().shortest().prefix(), "Description" => target.description().first_line(), "Current" => current_workspace}) ++ "\n"`)
}

func DecodeWorkspaces(result Result) ([]Workspace, error) { return decode[Workspace](result) }

type Snapshot struct {
	Stale           bool
	Diagnostics     string
	SnapshotFailed  bool
	Workspaces      []Workspace
	Files           []File
	Changes         []Change
	BookmarkGraph   []Change
	Bookmarks, Tags []Ref
	Remotes         []string
	RemoteURLs      map[string]string
}

func (s Snapshot) Working() Change {
	for _, c := range s.Changes {
		if c.Working {
			return c
		}
	}
	return Change{}
}
func decode[T any](res Result) ([]T, error) {
	if res.Err != nil {
		return nil, res.Err
	}
	var rows []T
	for _, line := range strings.Split(strings.TrimSpace(res.Stdout), "\n") {
		if line == "" {
			continue
		}
		var row T
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, fmt.Errorf("invalid JJ template output: %w", err)
		}
		rows = append(rows, row)
	}
	return rows, nil
}
func (r Runner) Read(args ...string) Result {
	return r.JJ(true, false, append([]string{"--ignore-working-copy"}, args...)...)
}
func (r Runner) ReadColor(args ...string) Result {
	const compactTime = `--config=template-aliases.'format_timestamp(timestamp)'='timestamp.ago().replace(" milliseconds", "ms").replace(" millisecond", "ms").replace(" seconds", "s").replace(" second", "s").replace(" minutes", "m").replace(" minute", "m").replace(" hours", "h").replace(" hour", "h").replace(" days", "d").replace(" day", "d").replace(" weeks", "w").replace(" week", "w").replace(" months", "mo").replace(" month", "mo").replace(" years", "y").replace(" year", "y")'`
	end := slices.Index(args, "--")
	if end < 0 {
		end = len(args)
	}
	var options, config []string
	for i := 0; i < end; i++ {
		if strings.HasPrefix(args[i], "--config=") || strings.HasPrefix(args[i], "--config-file=") {
			config = append(config, args[i])
		} else if (args[i] == "--config" || args[i] == "--config-file") && i+1 < end {
			config = append(config, args[i], args[i+1])
			i++
		} else {
			options = append(options, args[i])
		}
	}
	options = append(options, config...)
	options = append(options, compactTime)
	args = append(options, args[end:]...)
	return r.runColor(true, append([]string{"--ignore-working-copy"}, args...))
}
func (r Runner) ShowSummary(id string) Result {
	const template = `concat(
  "Commit ID: " ++ commit_id.shortest(40) ++ "\n",
  "Change ID: " ++ change_id.shortest(32) ++ "\n",
  surround("Bookmarks: ", "\n", separate(" ", local_bookmarks, remote_bookmarks)),
  surround("Tags     : ", "\n", tags),
  "Author   : " ++ format_detailed_signature(author) ++ "\n",
  "Committer: " ++ format_detailed_signature(committer) ++ "\n",
  if(config("ui.show-cryptographic-signatures").as_boolean(),
    "Signature: " ++ format_detailed_cryptographic_signature(signature) ++ "\n"),
  "\n",
  indent("    ", format_commit_description_full(self) ++ "\n"),
  "\n",
)`
	return r.ReadColor("show", "--summary", "-r", id, "-T", template)
}

type Operation struct {
	ID        string `json:"id"`
	Current   bool   `json:"current"`
	User      string `json:"user"`
	Workspace string `json:"workspace"`
	Label     string `json:"-"`
}

func DecodeOperations(result Result) ([]Operation, error) {
	if result.Err != nil {
		return nil, result.Err
	}
	var rows []Operation
	for _, line := range strings.Split(result.Stdout, "\n") {
		if strings.TrimSpace(Clean(line)) == "" {
			continue
		}
		metadata, label, ok := strings.Cut(line, "\t")
		var op Operation
		if !ok || json.Unmarshal([]byte(metadata), &op) != nil || op.ID == "" {
			return nil, fmt.Errorf("invalid operation log record: %q", metadata)
		}
		op.Label = label
		rows = append(rows, op)
	}
	return rows, nil
}

func (r Runner) OperationLog() Result {
	const template = `json({"id" => id, "current" => current_operation, "user" => user, "workspace" => workspace_name}) ++ "\t" ++ separate(" ", format_short_operation_id(id), format_timestamp(time.end()), description.first_line()) ++ "\n"`
	return r.ReadColor("--at-op=@", "op", "log", "--no-graph", "--limit", strconv.Itoa(r.historyLimit()), "-T", template)
}

func (r Runner) CurrentOperation() Result {
	return r.Read("--at-op=@", "op", "log", "--no-graph", "--limit", "1", "-T", "id")
}

func (r Runner) EvolutionLog(id string) Result {
	return r.ReadColor("--at-op=@", "evolog", "-r", id, "--limit", strconv.Itoa(r.historyLimit()))
}

func DecodeChanges(result Result) ([]Change, error) { return decode[Change](result) }

func (r Runner) Changes(revset string) Result {
	return r.Read("log", "--no-graph", "-r", revset, "-T", changesTemplate)
}

func (r Runner) BookmarkWork(target string) Result {
	descendants := "commit_id(" + target + ")+::"
	boundaries := descendants + " & (bookmarks() | remote_bookmarks() | tags() | merges())"
	query := descendants + " & visible_heads() & mutable() ~ working_copies() ~ (" + boundaries + ")::"
	const template = `json({"id" => commit_id, "change" => change_id, "idPrefix" => commit_id.shortest().prefix(), "changePrefix" => change_id.shortest().prefix(), "description" => description.first_line(), "conflict" => conflict, "empty" => empty}) ++ "\n"`
	return r.Read("log", "--no-graph", "-r", query, "-T", template)
}

func (r Runner) historyLimit() int {
	if r.HistoryLimit > 0 {
		return r.HistoryLimit
	}
	return DefaultHistoryLimit
}

func (r Runner) HistoryGraph(ids []string) Result {
	terms := make([]string, len(ids))
	for i, id := range ids {
		terms[i] = "commit_id(" + strconv.Quote(id) + ")"
	}
	return r.history(strings.Join(terms, " | "))
}

func (r Runner) history(revset string) Result {
	const template = `"LJ_NODE:" ++ ` + changeJSON + ` ++ "\t" ++ builtin_log_compact`
	return r.ReadColor("log", `--config=template-aliases.'format_short_signature(signature)'='signature.name().split(" ").map(|word| word.substr(0, 1).lower()).join("")'`, "--config=ui.log-word-wrap=false", "--config=ui.hyperlinks=false", "--limit", strconv.Itoa(r.historyLimit()), "-r", revset, "-T", template)
}

func DecodeHistory(res Result) ([]Change, error) {
	if res.Err != nil {
		return nil, res.Err
	}
	var rows []Change
	lines := strings.Split(strings.TrimSuffix(res.Stdout, "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		prefix, data, ok := strings.Cut(lines[i], "LJ_NODE:")
		if !ok {
			continue
		}
		data, header, ok := strings.Cut(data, "\t")
		var row Change
		if !ok || json.Unmarshal([]byte(data), &row) != nil {
			return nil, fmt.Errorf("invalid JJ graph metadata")
		}
		row.GraphHeader = prefix + header
		if i+1 < len(lines) {
			i++
			row.GraphDetail = lines[i]
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func (r Runner) BookmarkGraph() Result {
	const nodes = "bookmarks() | @"
	const revset = "(" + nodes + ") | (connected((" + nodes + ") | fork_point(" + nodes + ")) & forks())"
	return r.ReadColor("log", "--config=ui.log-word-wrap=false", "--config=ui.hyperlinks=false", "--config=ui.log-synthetic-elided-nodes=false", "-r", revset,
		"-T", `"LJ_NODE:" ++ `+changeJSON+` ++ "\n"`)
}

func DecodeBookmarkGraph(res Result) ([]Change, error) {
	if res.Err != nil {
		return nil, res.Err
	}
	var rows []Change
	for _, line := range strings.Split(strings.TrimSuffix(res.Stdout, "\n"), "\n") {
		prefix, data, ok := strings.Cut(line, "LJ_NODE:")
		if !ok {
			if len(rows) > 0 {
				rows[len(rows)-1].GraphDetail += line + "\n"
			}
			continue
		}
		var row Change
		if err := json.Unmarshal([]byte(data), &row); err != nil {
			return nil, fmt.Errorf("invalid bookmark graph metadata: %w", err)
		}
		row.GraphHeader = prefix
		rows = append(rows, row)
	}
	return rows, nil
}

func (r Runner) RepositoryHistory() Result {
	return r.history("@ | ::visible_heads()")
}

func (r Runner) RefHistory(id string) Result {
	return r.history("::commit_id(" + id + ")")
}

func (r Runner) FilterHistory(target, kind, value string) Result {
	base := "@ | ::visible_heads()"
	if target != "" {
		base = "::commit_id(" + target + ")"
	}
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(value)
	if kind == "Commit Contains" {
		const metadata = `json({"id" => commit_id, "text" => stringify(separate("\n", description, author.name(), author.email(), committer.name(), committer.email(), commit_id, change_id, local_bookmarks.map(|b| b.name()).join("\n"), remote_bookmarks.map(|b| b.name()).join("\n"), tags.map(|t| t.name()).join("\n")))}) ++ "\n"`
		result := r.Read("log", "--no-graph", "-r", base, "-T", metadata)
		rows, err := decode[struct{ ID, Text string }](result)
		if err != nil {
			result.Err = err
			return result
		}
		matches := []string{"none()"}
		for _, row := range rows {
			if strings.Contains(strings.ToLower(row.Text), strings.ToLower(value)) {
				matches = append(matches, "commit_id("+row.ID+")")
			}
		}
		return r.history(strings.Join(matches, " | "))
	}
	predicate := `author(substring-i:"` + quoted + `")`
	if kind == "Path" {
		predicate = `files(root:"` + quoted + `")`
	} else if kind == "File" {
		predicate = `files(root-file:"` + quoted + `")`
	} else if kind == "Commit Contains Changes" {
		predicate = `diff_lines(substring-i:"` + quoted + `")`
	}
	return r.history("(" + base + ") & " + predicate)
}

func Lookup(res Result) (Change, error) {
	rows, err := decode[Change](res)
	if err != nil {
		return Change{}, err
	}
	if len(rows) != 1 {
		return Change{}, fmt.Errorf("expected one revision, found %d", len(rows))
	}
	return rows[0], nil
}
func (r Runner) Description(id string) (string, Result, error) {
	res := r.Read("log", "--no-graph", "-r", id, "-T", `json(description) ++ "\n"`)
	rows, err := decode[string](res)
	if err != nil {
		return "", res, err
	}
	if len(rows) != 1 {
		return "", res, fmt.Errorf("expected one description, found %d", len(rows))
	}
	return strings.TrimSuffix(rows[0], "\n"), res, nil
}
func (r Runner) Refs(kind string) Result {
	return r.Read(kind, "list", "--all-remotes", "-T", refsTemplate)
}
func DecodeRefs(res Result) ([]Ref, error) {
	rows, err := decode[Ref](res)
	slices.SortStableFunc(rows, func(a, b Ref) int { return b.CommittedAt.Compare(a.CommittedAt) })
	return rows, err
}
func (r Runner) BookmarkDistances(workingID string, remote bool) (map[string]RefDistance, Result) {
	refs := "bookmarks()"
	if remote {
		refs = "remote_bookmarks()"
	}
	working := `coalesce(commit_id(` + workingID + `) ~ (empty() ~ merges()), commit_id(` + workingID + `)-)`
	template := `json({"id" => commit_id, "ahead" => if(commit_id.short(40) == "` + workingID + `", 0, revset("` + working + `..commit_id(" ++ commit_id ++ ")").len()), "behind" => if(commit_id.short(40) == "` + workingID + `", 0, revset("commit_id(" ++ commit_id ++ ")..` + working + `").len())}) ++ "\n"`
	result := r.Read("log", "--no-graph", "-r", refs, "-T", template)
	rows, err := decode[RefDistance](result)
	if err != nil {
		if result.Err == nil {
			result.Err, result.Stderr = err, err.Error()
		}
		return nil, result
	}
	distances := make(map[string]RefDistance, len(rows))
	for _, row := range rows {
		distances[row.ID] = row
	}
	return distances, result
}

type UpstreamDistance struct {
	Name, Remote  string
	Ahead, Behind [2]*int
}

func (r Runner) UpstreamDistances() ([]UpstreamDistance, Result) {
	const template = `if(remote && remote != "git" && tracking_present && normal_target && !synced, json({"name" => name, "remote" => remote, "ahead" => tracking_behind_count, "behind" => tracking_ahead_count}) ++ "\n")`
	result := r.Read("bookmark", "list", "--tracked", "-T", template)
	rows, err := decode[UpstreamDistance](result)
	if err != nil && result.Err == nil {
		result.Err, result.Stderr = err, err.Error()
	}
	return rows, result
}

func (r Runner) Snapshot(progress ...func(Snapshot)) (s Snapshot, results []Result, err error) {
	capture := func(res Result) Result {
		results = append(results, res)
		text := strings.TrimSpace(Clean(res.Stderr))
		if res.Err != nil || strings.Contains(strings.ToLower(text), "warning:") {
			if text == "" {
				text = res.Err.Error()
			}
			if s.Diagnostics != "" {
				s.Diagnostics += "\n"
			}
			s.Diagnostics += text
			s.SnapshotFailed = s.SnapshotFailed || res.Err != nil
			for _, report := range progress {
				report(s)
			}
		}
		return res
	}
	st := capture(r.JJ(true, false, "status"))
	if st.Err != nil {
		s.Stale = st.StaleWorkspace()
		if s.Stale {
			s.Workspaces, _ = DecodeWorkspaces(capture(r.Workspaces()))
		}
		return s, results, st.Err
	}
	changes := capture(r.RepositoryHistory())
	s.Changes, err = DecodeHistory(changes)
	if err != nil {
		return s, results, err
	}
	if s.Working().ID == "" {
		wc, e := Lookup(capture(r.Changes("@")))
		if e != nil {
			return s, results, e
		}
		s.Changes = append([]Change{wc}, s.Changes[:min(len(s.Changes), r.historyLimit()-1)]...)
	}
	s.Files, err = DecodeFiles(capture(r.Files(s.Working().ID)))
	if err != nil {
		return s, results, err
	}
	s.Bookmarks, err = DecodeRefs(capture(r.Refs("bookmark")))
	if err != nil {
		return s, results, err
	}
	s.BookmarkGraph, err = DecodeBookmarkGraph(capture(r.BookmarkGraph()))
	if err != nil {
		return s, results, err
	}
	s.Tags, err = DecodeRefs(capture(r.Refs("tag")))
	if err != nil {
		return s, results, err
	}
	s.Workspaces, err = DecodeWorkspaces(capture(r.Workspaces()))
	if err != nil {
		return s, results, err
	}
	rem := capture(r.Read("git", "remote", "list"))
	if rem.Err != nil {
		return s, results, rem.Err
	}
	s.RemoteURLs = DecodeRemotes(rem)
	for _, line := range strings.Split(rem.Stdout, "\n") {
		if fields := strings.Fields(line); len(fields) > 1 {
			s.Remotes = append(s.Remotes, fields[0])
		}
	}
	return s, results, nil
}
