package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNamedThemes(t *testing.T) {
	raw := `[themes."Warm Night"]
badge = "#c0a060"
badge_dim = false
active_border = "green"
cursor_background = 240
[themes.cool-blue]
badge = "aqua"
[colors]
theme = "Warm Night"
active_border = "blue"
`
	settings, err := Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if settings.Colors["badge"] != "#c0a060" || settings.Colors["active_border"] != "blue" || settings.Colors["badge_dim"] != false || settings.Colors["cursor_background"] != int64(240) {
		t.Fatalf("resolved colors: %+v", settings.Colors)
	}
	if len(settings.Themes) != 2 {
		t.Fatal("named themes missing")
	}
	for _, raw := range []string{`[colors]
theme="missing"`, `[colors]
badge="not-a-color"`, `[themes.test]
badge=256`, `[colors]
badge_dim="false"`, `[themes.test]
unknown="red"`} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Fatalf("invalid theme accepted: %s", raw)
		}
	}
	settings, err = Parse([]byte("[colors]\nbadge=42\nmetadata='default'\n"))
	if err != nil || len(settings.Colors) != 2 {
		t.Fatalf("partial override: %+v %v", settings, err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, _ := Path()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if err := SaveFollow(true); err != nil {
		t.Fatal(err)
	}
	settings, err = Load()
	if err != nil || settings.Colors["badge"] != "#c0a060" {
		t.Fatalf("follow toggle lost themes: %v", err)
	}
}

func TestSaveFollow(t *testing.T) {
	for _, raw := range []string{"", "# keep\nhistory_limit = 42\n", "# keep\n[bookmarks]\nfollow_flash = false\nfollow_nearest = false\n[selection]\ncursor_background = 238\n"} {
		t.Run(raw, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			path, err := Path()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			for _, enabled := range []bool{true, false, true} {
				if err := SaveFollow(enabled); err != nil {
					t.Fatal(err)
				}
				settings, err := Load()
				if err != nil || settings.Bookmarks.FollowNearest != enabled {
					t.Fatalf("load = %+v, %v", settings, err)
				}
				updated, _ := os.ReadFile(path)
				if strings.Contains(raw, "# keep") && !strings.Contains(string(updated), "# keep") {
					t.Fatal("comment lost")
				}
				if strings.Contains(raw, "follow_flash") && (settings.Bookmarks.FollowFlash == nil || *settings.Bookmarks.FollowFlash) {
					t.Fatal("flash preference lost")
				}
			}
		})
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := SaveFollow(true); err != nil {
		t.Fatal(err)
	}
	path, _ := Path()
	invalid := []byte("[broken")
	if err := os.WriteFile(path, invalid, 0600); err != nil {
		t.Fatal(err)
	}
	if err := SaveFollow(false); err == nil {
		t.Fatal("must reject invalid existing config")
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(invalid) {
		t.Fatal("invalid config modified")
	}
}

func TestHistoryLimit(t *testing.T) {
	for _, tt := range []struct {
		raw     string
		want    int
		invalid bool
	}{
		{"", 0, false},
		{"history_limit = 150", 150, false},
		{"history_limit = 0", 0, true},
		{"history_limit = -1", 0, true},
	} {
		s, err := Parse([]byte(tt.raw))
		if s.HistoryLimit != tt.want || (err != nil) != tt.invalid {
			t.Errorf("Parse(%q): limit = %d, error = %v", tt.raw, s.HistoryLimit, err)
		}
	}
}

func TestConfig(t *testing.T) {
	s, err := Parse([]byte(`[[commands]]
label = "Preview"
argv = ["printf", "%s", "{bookmark}"]
[[commands]]
label = "Invalid"
argv = ["printf", "{unknown}"]`))
	if err == nil || len(s.Commands) != 1 {
		t.Fatalf("settings: %+v, %v", s, err)
	}
	c := s.Commands[0]
	if c.Mode != "capture" || c.Scope != "global" {
		t.Fatalf("bad defaults: %+v", c)
	}
	if _, ok := c.Expand(nil); ok {
		t.Fatal("missing context accepted")
	}
	if args, ok := c.Expand(map[string]string{"bookmark": "a b; c"}); !ok || args[2] != "a b; c" {
		t.Fatal(args, ok)
	}
	s, err = Parse([]byte("[[commands]]\nlabel = 'Marked'\nkey = '<c-7>'\nmode = 'log'\nargv = ['printf', '{change_ids}']"))
	if err != nil || len(s.Commands) != 1 {
		t.Fatalf("list placeholder rejected: %v", err)
	}
}

func TestSelectionSettings(t *testing.T) {
	s, err := Parse([]byte("[selection]\ncursor_background = 238\nmarked_background = 234"))
	if err != nil || s.Selection.Cursor == nil || *s.Selection.Cursor != 238 || s.Selection.Marked == nil || *s.Selection.Marked != 234 {
		t.Fatalf("selection = %+v, error = %v", s.Selection, err)
	}
	for _, value := range []string{"-1", "256", "\"gray\""} {
		for _, key := range []string{"cursor_background", "marked_background"} {
			if _, err := Parse([]byte("[selection]\n" + key + " = " + value)); err == nil {
				t.Errorf("accepted invalid %s = %s", key, value)
			}
		}
	}
}

func TestEditorSettings(t *testing.T) {
	for _, value := range []string{
		`"vim -f"`,
		`["code", "--wait"]`,
		`{ command = ["vim", "-f"], env = { TERM = "xterm" } }`,
	} {
		for _, key := range []string{"editor", "merge-editor"} {
			s, err := Parse([]byte("[ui]\n" + key + " = " + value))
			if err != nil || s.UI.Editor == nil && s.UI.MergeEditor == nil {
				t.Errorf("%s = %s: %+v, %v", key, value, s.UI, err)
			}
		}
	}
	for _, value := range []string{`""`, `[]`, `[""]`, `[1]`, `false`, `{ command = ["vim"] }`, `{ command = "vim", env = {} }`, `{ command = ["vim"], env = { X = 1 } }`, `{ command = ["vim"], env = {}, typo = true }`} {
		if _, err := Parse([]byte("[ui]\neditor = " + value)); err == nil {
			t.Errorf("accepted invalid editor: %s", value)
		}
	}
	if _, err := Parse([]byte("[ui]\nmerge_editor = 'meld'")); err == nil {
		t.Error("accepted non-JJ key spelling")
	}
}

func TestCommandInputs(t *testing.T) {
	raw := `[[commands]]
label = "Restore"
argv = ["jj", "restore", "--from", "{from}", "--into", "{to}"]
inputs = [
  { name = "from", title = "From bookmark", type = "bookmark" },
  { name = "to", title = "To revision", type = "revision" },
]`
	s, err := Parse([]byte(raw))
	if err != nil || len(s.Commands) != 1 || len(s.Commands[0].Inputs) != 2 {
		t.Fatalf("inputs: %+v %v", s, err)
	}
	fileCommand := s.Commands[0]
	fileCommand.Inputs = append([]CommandInput(nil), fileCommand.Inputs...)
	fileCommand.Inputs[0].Type = "file"
	if err := fileCommand.validate(); err != nil {
		t.Fatalf("file input rejected: %v", err)
	}
	args, ok := s.Commands[0].Expand(map[string]string{"from": "local/provisioning", "to": "full-id"})
	if !ok || args[3] != "local/provisioning" || args[5] != "full-id" {
		t.Fatalf("expanded %q, %v", args, ok)
	}
	for _, input := range []CommandInput{
		{Name: "from", Title: "From", Type: "text"},
		{Name: "from", Type: "bookmark"},
		{Name: "not used", Title: "From", Type: "bookmark"},
		{Name: "unused", Title: "From", Type: "bookmark"},
		{Name: "bookmark", Title: "From", Type: "bookmark"},
	} {
		c := s.Commands[0]
		c.Inputs = []CommandInput{input}
		if c.validate() == nil {
			t.Errorf("accepted invalid input: %+v", input)
		}
	}
	c := s.Commands[0]
	c.Inputs = append(c.Inputs, c.Inputs[0])
	if c.validate() == nil {
		t.Fatal("accepted duplicate input")
	}
}
