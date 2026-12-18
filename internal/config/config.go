package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/pelletier/go-toml/v2"
)

type Command struct {
	Label, Scope, Key, Mode string
	Argv                    []string
	Inputs                  []CommandInput
}
type CommandInput struct {
	Name, Title, Type string
}
type Settings struct {
	Commands     []Command
	HistoryLimit int
	UI           EditorSettings
	Selection    SelectionSettings
	Bookmarks    BookmarkSettings
	Colors       map[string]any
	Themes       map[string]map[string]any
}
type BookmarkSettings struct {
	FollowNearest bool  `toml:"follow_nearest"`
	FollowFlash   *bool `toml:"follow_flash"`
}

func Path() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(dir) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "lj", "config.toml"), nil
}

func SaveFollow(enabled bool) error {
	path, err := Path()
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	document := make(map[string]any)
	if err := toml.Unmarshal(raw, &document); err != nil {
		return err
	}
	lines := strings.Split(string(raw), "\n")
	start, end := -1, len(lines)
	for i, line := range lines {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if line == "[bookmarks]" {
			start = i
			continue
		}
		if start >= 0 && strings.HasPrefix(line, "[") {
			end = i
			break
		}
	}
	value := fmt.Sprintf("follow_nearest = %t", enabled)
	if start < 0 {
		lines = append(lines, "[bookmarks]", value, "")
	} else {
		found := false
		key := regexp.MustCompile(`^\s*follow_nearest\s*=`)
		for i := start + 1; i < end; i++ {
			if key.MatchString(lines[i]) {
				lines[i] = value
				found = true
				break
			}
		}
		if !found {
			lines = append(lines[:end], append([]string{value}, lines[end:]...)...)
		}
	}
	updated := []byte(strings.Join(lines, "\n"))
	var check Settings
	check, err = Parse(updated)
	section, ok := document["bookmarks"].(map[string]any)
	if !ok {
		section = make(map[string]any)
		document["bookmarks"] = section
	}
	section["follow_nearest"] = enabled
	var after map[string]any
	parseErr := toml.Unmarshal(updated, &after)
	if err != nil || parseErr != nil || !reflect.DeepEqual(document, after) || check.Bookmarks.FollowNearest != enabled {
		return errors.New("could not safely update bookmarks.follow_nearest")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.Write(updated)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

type SelectionSettings struct {
	Cursor *int `toml:"cursor_background"`
	Marked *int `toml:"marked_background"`
}
type EditorSettings struct {
	Editor      any `toml:"editor"`
	MergeEditor any `toml:"merge-editor"`
}

func Load() (Settings, error) {
	path, err := Path()
	if err != nil {
		return Settings{}, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, errors.New("could not read lj config")
	}
	return Parse(raw)
}
func Parse(raw []byte) (Settings, error) {
	var src struct {
		Commands     []Command
		HistoryLimit *int `toml:"history_limit"`
		UI           EditorSettings
		Selection    SelectionSettings
		Bookmarks    BookmarkSettings
		Colors       map[string]any
		Themes       map[string]map[string]any
	}
	var dst Settings
	if err := toml.NewDecoder(strings.NewReader(string(raw))).DisallowUnknownFields().Decode(&src); err != nil {
		return dst, errors.New("invalid TOML or unknown field in lj config")
	}
	var problems []error
	dst.Themes = src.Themes
	dst.Colors = make(map[string]any)
	roles := map[string]bool{"badge": true, "active_border": true, "inactive_border": true, "search": true, "metadata": true, "cursor_background": true, "marked_background": true, "badge_dim": true}
	clean := func(values map[string]any, section string) map[string]any {
		valid := make(map[string]any)
		for role, value := range values {
			if role == "theme" && section == "colors" {
				continue
			}
			ok := false
			if role == "badge_dim" {
				_, ok = value.(bool)
			} else {
				_, ok = Color(value)
			}
			if !roles[role] || !ok {
				problems = append(problems, fmt.Errorf("invalid %s.%s", section, role))
				continue
			}
			valid[role] = value
		}
		return valid
	}
	for name, theme := range src.Themes {
		dst.Themes[name] = clean(theme, "themes."+name)
	}
	if value, exists := src.Colors["theme"]; exists {
		name, ok := value.(string)
		theme, found := dst.Themes[name]
		if !ok || !found {
			problems = append(problems, errors.New("colors.theme must name an installed theme"))
		} else {
			for role, value := range theme {
				dst.Colors[role] = value
			}
		}
	}
	for role, value := range clean(src.Colors, "colors") {
		dst.Colors[role] = value
	}
	for name, value := range map[string]*int{"cursor_background": src.Selection.Cursor, "marked_background": src.Selection.Marked} {
		if value != nil && (*value < 0 || *value > 255) {
			problems = append(problems, fmt.Errorf("selection.%s must be a color index from 0 to 255", name))
			if name == "cursor_background" {
				src.Selection.Cursor = nil
			} else {
				src.Selection.Marked = nil
			}
		}
	}
	dst.Selection = src.Selection
	dst.Bookmarks = src.Bookmarks
	for name, value := range map[string]any{"editor": src.UI.Editor, "merge-editor": src.UI.MergeEditor} {
		if value == nil {
			continue
		}
		if !editorCommand(value) {
			problems = append(problems, fmt.Errorf("ui.%s must be a command string, nonempty string array, or { command = [...], env = {...} }", name))
			continue
		}
		if name == "editor" {
			dst.UI.Editor = value
		} else {
			dst.UI.MergeEditor = value
		}
	}
	if src.HistoryLimit != nil {
		if *src.HistoryLimit > 0 {
			dst.HistoryLimit = *src.HistoryLimit
		} else {
			problems = append(problems, errors.New("history_limit must be a positive integer"))
		}
	}
	for i, c := range src.Commands {
		if c.Scope == "" {
			c.Scope = "global"
		}
		if c.Mode == "" {
			c.Mode = "capture"
		}
		if err := c.validate(); err != nil {
			problems = append(problems, fmt.Errorf("custom command %d: %w", i+1, err))
			continue
		}
		dst.Commands = append(dst.Commands, c)
	}
	return dst, errors.Join(problems...)
}
func Color(value any) (tcell.Color, bool) {
	switch v := value.(type) {
	case int64:
		if v >= 0 && v <= 255 {
			return tcell.PaletteColor(int(v)), true
		}
	case int:
		if v >= 0 && v <= 255 {
			return tcell.PaletteColor(v), true
		}
	case string:
		if v == "default" {
			return tcell.ColorDefault, true
		}
		color := tcell.GetColor(v)
		if color.Valid() {
			return color, true
		}
	}
	return tcell.ColorDefault, false
}

func editorCommand(value any) bool {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v) != "" && !strings.ContainsRune(v, 0)
	case []any:
		if len(v) == 0 {
			return false
		}
		for i, arg := range v {
			s, ok := arg.(string)
			if !ok || strings.ContainsRune(s, 0) || i == 0 && strings.TrimSpace(s) == "" {
				return false
			}
		}
		return true
	case map[string]any:
		command, ok := v["command"].([]any)
		env, envOK := v["env"].(map[string]any)
		if len(v) != 2 || !ok || !envOK || !editorCommand(command) {
			return false
		}
		for key, value := range env {
			s, ok := value.(string)
			if !ok || key == "" || strings.ContainsAny(key, "=\x00") || strings.ContainsRune(s, 0) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func (c Command) validate() error {
	if strings.TrimSpace(c.Label) == "" || len(c.Argv) == 0 || c.Argv[0] == "" {
		return errors.New("label and argv are required")
	}
	if c.Scope != "global" && c.Scope != "bookmarks" && c.Scope != "changes" {
		return errors.New("scope must be global, bookmarks, or changes")
	}
	if c.Mode != "capture" && c.Mode != "terminal" && c.Mode != "log" {
		return errors.New("mode must be capture, terminal, or log")
	}
	if c.Key != "" {
		r := []rune(c.Key)
		plain := len(r) == 1 && unicode.IsGraphic(r[0]) && !unicode.IsSpace(r[0])
		ctrl := len(c.Key) == 5 && strings.HasPrefix(c.Key, "<c-") && c.Key[4] == '>' && strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789", rune(c.Key[3]))
		if !plain && !ctrl {
			return errors.New("key must be a printable non-space character or a Ctrl chord such as <c-7>")
		}
	}
	names := map[string]bool{}
	for _, input := range c.Inputs {
		if input.Name == "" || strings.IndexFunc(input.Name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' }) >= 0 || strings.TrimSpace(input.Title) == "" {
			return errors.New("inputs require a name (letters, digits, underscores) and title")
		}
		if input.Type != "bookmark" && input.Type != "revision" && input.Type != "file" {
			return errors.New("input type must be bookmark, revision, or file")
		}
		if names[input.Name] || strings.Contains("|bookmark|remote|change_id|change_ids|commit_id|repo_root|diff_base|diff_head|", "|"+input.Name+"|") {
			return errors.New("input names must be unique and must not replace built-in placeholders")
		}
		names[input.Name] = true
		used := false
		for _, arg := range c.Argv {
			used = used || arg == "{"+input.Name+"}"
		}
		if !used {
			return errors.New("each input must appear as a whole argv placeholder")
		}
	}
	for _, arg := range c.Argv {
		if placeholder(arg) && !names[strings.TrimSuffix(strings.TrimPrefix(arg, "{"), "}")] && arg != "{bookmark}" && arg != "{remote}" && arg != "{change_id}" && arg != "{change_ids}" && arg != "{commit_id}" && arg != "{repo_root}" && arg != "{diff_base}" && arg != "{diff_head}" {
			return errors.New("unknown placeholder")
		}
	}
	if placeholder(c.Argv[0]) {
		return errors.New("executable cannot be a placeholder")
	}
	return nil
}
func placeholder(s string) bool { return strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}") }
func (c Command) Expand(values map[string]string, changeIDs ...string) ([]string, bool) {
	argv := make([]string, 0, len(c.Argv))
	for _, arg := range c.Argv {
		if arg == "{change_ids}" {
			if len(changeIDs) == 0 {
				return nil, false
			}
			argv = append(argv, changeIDs...)
			continue
		}
		if placeholder(arg) {
			arg = values[arg[1:len(arg)-1]]
			if arg == "" {
				return nil, false
			}
		}
		argv = append(argv, arg)
	}
	return argv, true
}
