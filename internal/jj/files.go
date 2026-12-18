package jj

import (
	"fmt"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

func EditFile(id, name string, merge bool, editor any) []string {
	var args []string
	if editor != nil {
		key := "editor"
		if merge {
			key = "merge-editor"
		}
		var value strings.Builder
		_ = toml.NewEncoder(&value).SetTablesInline(true).Encode(map[string]any{key: editor})
		_, encoded, _ := strings.Cut(value.String(), " = ")
		args = append(args, "--config=ui."+key+"="+strings.TrimSpace(encoded))
	}
	if merge {
		return append(append(args, "resolve", "-r", id, "--"), fileArgs([]string{name})...)
	}
	return append(args, "file", "edit", "-r", id, "--", "./"+name)
}

const filesTemplate = `json({"path" => path, "status" => status_char, "source" => if(status_char == "R", self.source().path(), "")}) ++ "\n"`

type File struct {
	Path, Status, Source string
}

func (f File) Paths() []string {
	if f.Source != "" {
		return []string{f.Source, f.Path}
	}
	return []string{f.Path}
}

func (r Runner) Files(id string) Result {
	result := r.Read("diff", "-r", id, "-T", filesTemplate)
	if result.Err != nil {
		return result
	}
	conflicts := r.Read("file", "list", "-r", id, "-T", `if(conflict, json({"path" => path, "status" => "!"}) ++ "\n")`)
	result.Args = append(result.Args, append([]string{";"}, conflicts.Args...)...)
	result.Stdout += conflicts.Stdout
	result.Stderr += conflicts.Stderr
	result.Err = conflicts.Err
	return result
}

func (r Runner) TreeFiles(id string) Result {
	return r.Read("file", "list", "-r", id, "-T", `json({"path" => path, "status" => if(conflict, "!", "")}) ++ "\n"`)
}

func DecodeFiles(res Result) ([]File, error) {
	rows, err := decode[File](res)
	if err != nil {
		return nil, err
	}
	var files []File
	seen := make(map[string]int)
	for _, f := range rows {
		if i, ok := seen[f.Path]; ok {
			files[i].Status = f.Status
		} else {
			seen[f.Path] = len(files)
			files = append(files, f)
		}
	}
	return files, nil
}

func SplitFiles(id string, paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	return append([]string{"split", "-r", id, "--"}, fileArgs(paths)...)
}

func MoveFiles(from, into string, paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	return append([]string{"squash", "--from", from, "--into", into, "--keep-emptied", "--"}, fileArgs(paths)...)
}

func RestoreFiles(from, into string, paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	return append([]string{"restore", "--from", from, "--into", into, "--"}, fileArgs(paths)...)
}

func DiscardFiles(id string, paths []string) []string {
	if id == "" || len(paths) == 0 {
		return nil
	}
	return append([]string{"restore", "--changes-in", id, "--"}, fileArgs(paths)...)
}

func ShowFile(id, path string) []string {
	return append([]string{"file", "show", "-r", id, "--"}, fileArgs([]string{path})...)
}

func fileArgs(paths []string) []string {
	escape := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)
	args := make([]string, 0, len(paths))
	for _, path := range paths {
		args = append(args, `root-file:"`+escape.Replace(path)+`"`)
	}
	return args
}

func FileDiff(id string, f File) []string {
	if f.Status == "!" {
		return ShowFile(id, f.Path)
	}
	return append([]string{"diff", "--git", "-r", id, "--"}, fileArgs(f.Paths())...)
}

func (r Runner) HunkDiff(id string, paths []string, color bool) Result {
	args := append([]string{"diff", "--git", "--context", "3", "-r", id, "--"}, fileArgs(paths)...)
	if color {
		return r.ReadColor(append([]string{`--config=colors."diff token".underline=false`}, args...)...)
	}
	return r.Read(args...)
}

func UnselectedPatch(name string, lines []string, base int, hunks []int, marked map[int]bool) (string, error) {
	var patch strings.Builder
	offset := 0
	for i, header := range hunks {
		end := len(lines)
		if i+1 < len(hunks) {
			end = hunks[i+1] - base
		}
		var oldStart, oldCount, start, count int
		if n, _ := fmt.Sscanf(lines[header-base], "@@ -%d,%d +%d,%d @@", &oldStart, &oldCount, &start, &count); n != 4 {
			return "", fmt.Errorf("Unsupported hunk header; use the native JJ editor")
		}
		var body strings.Builder
		kept, seen, original, omitted := 0, 0, 0, 0
		for j := header + 1; j < base+end; j++ {
			line := lines[j-base]
			if line == "" || !strings.ContainsAny(line[:1], " +-") {
				return "", fmt.Errorf("Incomplete hunk; refresh before committing")
			}
			selected := marked[j]
			noNewline := j+1 < base+end && lines[j+1-base] == `\ No newline at end of file`
			if noNewline {
				j++
			}
			if line[0] != '+' {
				original++
			}
			if line[0] != '-' {
				seen++
			}
			if selected {
				if line[0] == '-' {
					continue
				}
				line = " " + line[1:]
			} else if line[0] != ' ' {
				omitted++
			}
			if line[0] != '+' {
				kept++
			}
			body.WriteString(line + "\n")
			if noNewline && line[0] == '-' {
				for k := j + 1; k < base+end; k++ {
					if marked[k] && strings.HasPrefix(lines[k-base], "+") {
						noNewline = false
						break
					}
				}
			}
			if noNewline {
				body.WriteString("\\ No newline at end of file\n")
			}
		}
		if seen != count || original != oldCount {
			return "", fmt.Errorf("Incomplete hunk; refresh before committing")
		}
		if omitted == 0 {
			continue
		}
		if patch.Len() == 0 {
			fmt.Fprintln(&patch, lines[0])
			if strings.HasPrefix(lines[1], "deleted file mode ") {
				fmt.Fprintln(&patch, lines[1])
				fmt.Fprintf(&patch, "--- a/%s\n+++ /dev/null\n", name)
			} else {
				fmt.Fprintf(&patch, "--- a/%s\n+++ b/%s\n", name, name)
			}
		}
		partial := start + offset
		if count == 0 {
			partial++
		}
		if kept == 0 {
			partial--
		}
		fmt.Fprintf(&patch, "@@ -%d,%d +%d,%d @@\n", partial, kept, start, count)
		patch.WriteString(body.String())
		offset += kept - count
	}
	return patch.String(), nil
}

func (r Runner) WithReversePatch(patch string) Runner {
	r.patch = patch
	return r
}

func CommitFiles(message string, paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	return append([]string{"commit", "--message", message, "--"}, fileArgs(paths)...)
}

func AbsorbFiles(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	return append([]string{"absorb", "--"}, fileArgs(paths)...)
}

func AmendFiles(from, into string, paths []string) []string {
	if from == "" || into == "" || len(paths) == 0 {
		return nil
	}
	return append([]string{"squash", "--from", from, "--into", into, "--keep-emptied", "--use-destination-message", "--"}, fileArgs(paths)...)
}

func ResetWorkingCopy(target, previous string, soft bool) [][]string {
	steps := [][]string{{"new", target}}
	if soft {
		steps = append(steps, []string{"restore", "--from", previous, "--into", "@"})
	}
	return steps
}
