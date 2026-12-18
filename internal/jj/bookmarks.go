package jj

import "strings"

func Exact(name string) string { return "exact:" + name }
func Symbol(name string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name) + `"`
}
func CreateBookmark(name, id string) []string {
	return []string{"bookmark", "create", "--revision", id, "--", name}
}
func RenameBookmark(old, name string) []string {
	return []string{"bookmark", "rename", "--", old, name}
}
func TrackBookmark(ref Ref) []string {
	verb := "track"
	if ref.Tracked {
		verb = "untrack"
	}
	return []string{"bookmark", verb, "--", Symbol(ref.Name) + "@" + Symbol(ref.Remote)}
}
func DecodeRemotes(result Result) map[string]string {
	remotes := make(map[string]string)
	for _, line := range strings.Split(result.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if fields := strings.Fields(line); len(fields) > 1 {
			remotes[fields[0]] = strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
		}
	}
	return remotes
}

func AddRemote(name, url string) []string {
	return []string{"git", "remote", "add", "--", name, url}
}
func RenameRemote(old, name string) []string {
	return []string{"git", "remote", "rename", "--", old, name}
}
func SetRemoteURL(name, url string) []string {
	return []string{"git", "remote", "set-url", "--", name, url}
}
func RemoveRemote(name string) []string {
	return []string{"git", "remote", "remove", "--", name}
}

func Fetch(remote string) []string { return []string{"git", "fetch", "--remote", Exact(remote)} }
func Push(kind, name, remote string) []string {
	return []string{"git", "push", "--" + kind, Exact(name), "--remote", Exact(remote)}
}
func Tug(name, id string) []string {
	return []string{"bookmark", "move", "--to", id, "--", Exact(name)}
}
func TugBackwards(name, id string) []string {
	return append([]string{"bookmark", "move", "--allow-backwards"}, Tug(name, id)[2:]...)
}
func Rebase(source, dest string) []string {
	return []string{"rebase", "--branch", source, "--onto", dest}
}
func CreateTag(name, id string) []string { return []string{"tag", "set", "--revision", id, "--", name} }
