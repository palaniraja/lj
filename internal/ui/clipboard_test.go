package ui

import (
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"

	"lj/internal/jj"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestClipboardCommand(t *testing.T) {
	for _, tc := range []struct {
		name, platform, wayland, display string
		tools                            []string
		want                             []string
	}{
		{"macOS", "darwin", "", "", []string{"/usr/bin/pbcopy"}, []string{"/usr/bin/pbcopy"}},
		{"Wayland", "linux", "wayland-0", "", []string{"wl-copy"}, []string{"wl-copy"}},
		{"X11", "linux", "", ":0", []string{"xclip"}, []string{"xclip", "-selection", "clipboard"}},
		{"xsel", "linux", "", ":0", []string{"xsel"}, []string{"xsel", "--clipboard", "--input"}},
		{"prefer Wayland", "linux", "wayland-0", ":0", []string{"wl-copy", "xclip"}, []string{"wl-copy"}},
		{"XWayland fallback", "linux", "wayland-0", ":0", []string{"xclip"}, []string{"xclip", "-selection", "clipboard"}},
		{"missing tool", "linux", "wayland-0", "", nil, nil},
		{"headless", "linux", "", "", []string{"wl-copy", "xclip"}, nil},
		{"missing pbcopy", "darwin", "", "", nil, nil},
		{"unsupported", "other", "", "", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			getenv := func(key string) string {
				if key == "WAYLAND_DISPLAY" {
					return tc.wayland
				}
				if key == "DISPLAY" {
					return tc.display
				}
				return ""
			}
			lookPath := func(name string) (string, error) {
				if slices.Contains(tc.tools, name) {
					return name, nil
				}
				return "", exec.ErrNotFound
			}
			got, err := clipboardCommand(tc.platform, getenv, lookPath)
			if !slices.Equal(got, tc.want) || (err != nil) != (tc.want == nil) {
				t.Fatalf("command = %v, error = %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestLocalMacClipboardInsideTmux(t *testing.T) {
	getenv := func(name string) string {
		if name == "TMUX" {
			return "test"
		}
		return ""
	}
	args, err := clipboardCommand("darwin", getenv, func(name string) (string, error) { return name, nil })
	if err != nil || !slices.Equal(args, []string{"/usr/bin/pbcopy"}) {
		t.Fatalf("local macOS tmux command = %v, error = %v", args, err)
	}
	args, err = clipboardCommand("darwin", func(name string) string {
		if name == "SSH_CONNECTION" {
			return "remote"
		}
		return getenv(name)
	}, func(name string) (string, error) { return name, nil })
	if err != nil || !slices.Equal(args, []string{"tmux", "load-buffer", "-w", "-"}) {
		t.Fatalf("remote macOS tmux command = %v, error = %v", args, err)
	}
}

func TestSystemClipboard(t *testing.T) {
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_TTY", "")
	t.Setenv("TMUX", "")
	if runtime.GOOS != "darwin" || os.Getenv("LJ_TEST_SYSTEM_CLIPBOARD") != "1" {
		t.Skip("requires macOS and LJ_TEST_SYSTEM_CLIPBOARD=1")
	}
	previous, err := exec.Command("/usr/bin/pbpaste").Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := writeClipboard(nil, string(previous)); err != nil {
			t.Errorf("restore clipboard: %v", err)
		}
	})
	want := "lj clipboard verification ○ 界"
	if err := writeClipboard(nil, want); err != nil {
		t.Fatal(err)
	}
	got, err := exec.Command("/usr/bin/pbpaste").Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("system clipboard did not receive copied text")
	}
}

func TestClipboardBindings(t *testing.T) {
	screen := tcell.NewSimulationScreen("")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	a := &app{footer: textView(), focus: changes, source: changes, log: revisionListView()}
	a.clipboard = func(text string) error {
		screen.SetClipboard([]byte(text))
		return nil
	}
	for p := range a.views {
		a.views[p] = listView(false)
	}
	a.views[changes] = a.log
	a.changesShown = []jj.Change{{ID: strings.Repeat("a", 40), Change: strings.Repeat("z", 32)}}
	a.log.AddItem("[red]○ revision[-]", "description", 0, nil)
	a.bindings = a.defaultBindings()
	check := func(event *tcell.EventKey, want string) {
		t.Helper()
		if a.keys(event) != nil {
			t.Fatalf("copy key was not handled: %v", event)
		}
		if got := string(screen.GetClipboardData()); got != want {
			t.Fatalf("clipboard = %q, want %q", got, want)
		}
	}
	check(tcell.NewEventKey(tcell.KeyCtrlO, 0, 0), a.changesShown[0].ID)
	check(tcell.NewEventKey(tcell.KeyRune, 'o', tcell.ModCtrl), a.changesShown[0].ID)
	check(tcell.NewEventKey(tcell.KeyCtrlO, 0, tcell.ModAlt), a.changesShown[0].Change)
	check(tcell.NewEventKey(tcell.KeyRune, 'o', tcell.ModCtrl|tcell.ModMeta), a.changesShown[0].Change)
	check(tcell.NewEventKey(tcell.KeyRune, 'o', tcell.ModCtrl|tcell.ModAlt), a.changesShown[0].Change)
	check(tcell.NewEventKey(tcell.KeyRune, 'y', 0), "○ revision")
	a.focus, a.source = bookmarks, bookmarks
	a.refs = listView(false)
	a.refs.AddItem("topic", "", 0, nil)
	a.refsShown = []jj.Ref{{Name: "topic", Target: "full-commit", Change: "full-change"}}
	a.views[bookmarks] = a.refs
	check(tcell.NewEventKey(tcell.KeyCtrlO, 0, 0), "full-commit")
	check(tcell.NewEventKey(tcell.KeyCtrlO, 0, tcell.ModMeta), "full-change")
	a.focus = preview
	a.previewView = textView().SetDynamicColors(true).SetText("first\n[green]second[-]\nthird")
	a.views[preview] = a.previewView
	a.previewView.ScrollTo(1, 0)
	check(tcell.NewEventKey(tcell.KeyRune, 'y', 0), "second")
	a.modal = &menu{view: listView(false)}
	a.modal.view.AddItem("[aqua]Menu line[-]", "", 0, nil)
	check(tcell.NewEventKey(tcell.KeyRune, 'y', 0), "Menu line")
	a.clipboard = func(string) error { return exec.ErrNotFound }
	a.keys(tcell.NewEventKey(tcell.KeyRune, 'y', 0))
	if !strings.HasPrefix(a.message, "Clipboard copy failed:") || a.messageColor != "yellow" {
		t.Fatalf("clipboard failure was not reported: %q", a.message)
	}
	a.input = tview.NewInputField()
	if a.keys(tcell.NewEventKey(tcell.KeyRune, 'y', 0)) == nil {
		t.Fatal("copy binding consumed input text")
	}
}

func TestCommandLogVisualCopy(t *testing.T) {
	for _, details := range []bool{false, true} {
		a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: history, journal: listView(false)}
		for p := range a.views {
			a.views[p] = listView(false)
		}
		a.views[history] = a.journal
		a.bindings = a.defaultBindings()
		view := a.journal
		if details {
			a.output("Command Output", "one\ntwo\nthree\nfour")
			view = a.modal.view
		} else {
			for _, line := range []string{"one", "two", "three", "four"} {
				view.AddItem(line, "", 0, nil)
			}
		}
		var copied string
		a.clipboard = func(text string) error { copied = text; return nil }
		press := func(key tcell.Key, r rune) {
			t.Helper()
			if a.keys(tcell.NewEventKey(key, r, 0)) != nil {
				t.Fatalf("unhandled %v %q", key, r)
			}
		}
		press(tcell.KeyRune, 'v')
		press(tcell.KeyRune, 'j')
		press(tcell.KeyDown, 0)
		press(tcell.KeyRune, 'k')
		press(tcell.KeyRune, 'y')
		if copied != "one\ntwo" {
			t.Fatalf("details %t: copied %q", details, copied)
		}
		press(tcell.KeyEscape, 0)
		if view.copySelection || details && a.modal == nil {
			t.Fatal("Esc must clear selection without closing details")
		}
	}
}

func TestCommandLogMultilineCopy(t *testing.T) {
	for _, details := range []bool{false, true} {
		name := "Command Log"
		if details {
			name = "Command Details"
		}
		t.Run(name, func(t *testing.T) {
			a := &app{screen: tview.NewApplication(), pages: tview.NewPages(), footer: textView(), focus: history, source: changes, journal: listView(false)}
			for p := range a.views {
				a.views[p] = listView(false)
			}
			a.views[history] = a.journal
			a.bindings = a.defaultBindings()
			a.record(jj.Result{Args: []string{"jj", "status"}, Stdout: "\x1b[31mone\x1b[0m\ntwo [literal]\nthree\nfour\nfive"})
			view := a.journal
			want := "ok  jj status"
			if details {
				view.InputHandler()(tcell.NewEventKey(tcell.KeyEnter, 0, 0), func(tview.Primitive) {})
				if a.modal == nil || !a.modal.copyLines || !strings.Contains(a.modal.heading(), "Shift+↑/↓ Select") {
					t.Fatal("Command Log must open selectable details with copy hints")
				}
				a.output("Command Output", "\x1b[31mone\x1b[0m\ntwo [literal]\nthree\nfour\nfive")
				view = a.modal.view
				want = "one\ntwo [literal]"
			} else {
				a.record(jj.Result{Args: []string{"jj", "log"}}, jj.Result{Args: []string{"jj", "diff"}})
				want = "ok  jj diff\nok  jj log"
			}
			var copied string
			a.clipboard = func(text string) error { copied = text; return nil }
			screen := tcell.NewSimulationScreen("")
			if err := screen.Init(); err != nil {
				t.Fatal(err)
			}
			defer screen.Fini()
			screen.SetSize(100, 12)
			view.Focus(func(tview.Primitive) {})
			draw := func() {
				view.SetRect(0, 0, 100, 7)
				view.Draw(screen)
			}
			draw()
			press := func(key tcell.Key, ch rune, mod tcell.ModMask) {
				t.Helper()
				if a.keys(tcell.NewEventKey(key, ch, mod)) != nil {
					t.Fatalf("unhandled key %v", key)
				}
			}
			press(tcell.KeyDown, 0, tcell.ModShift)
			draw()
			x, y, _, _ := view.GetInnerRect()
			offset, _ := view.GetOffset()
			anchorY := y + view.copyAnchor - offset
			_, _, style, _ := screen.GetContent(x, anchorY)
			fg, bg, attrs := style.Decompose()
			wantFG := tcell.ColorGreen
			if details {
				wantFG = tcell.ColorMaroon
			}
			if fg != wantFG || bg != tcell.PaletteColor(238) || attrs&tcell.AttrReverse != 0 {
				t.Fatalf("selection lost foreground/background style: %v", style)
			}
			_, _, style, _ = screen.GetContent(x, anchorY+1)
			_, bg, _ = style.Decompose()
			if bg != tcell.PaletteColor(238) {
				t.Fatalf("selection cursor background = %v", bg)
			}
			press(tcell.KeyRune, 'y', 0)
			if copied != want {
				t.Fatalf("copied %q, want %q", copied, want)
			}
			press(tcell.KeyDown, 0, tcell.ModShift)
			press(tcell.KeyUp, 0, tcell.ModShift)
			press(tcell.KeyRune, 'y', 0)
			if copied != want {
				t.Fatalf("shrinking selection copied %q", copied)
			}
			press(tcell.KeyEscape, 0, 0)
			if view.copySelection || a.focus != history || details && a.modal == nil {
				t.Fatal("Esc must clear selection before leaving the view")
			}
			press(tcell.KeyUp, 0, tcell.ModShift)
			press(tcell.KeyRune, 'y', 0)
			if copied != want {
				t.Fatalf("upward selection copied %q", copied)
			}
			if details {
				view.SetDrawFunc(nil)
				view.SetRect(0, 0, 100, 5)
				for i := 0; i < 10; i++ {
					press(tcell.KeyDown, 0, tcell.ModShift)
				}
				view.Draw(screen)
				press(tcell.KeyRune, 'y', 0)
				offset, _ := view.GetOffset()
				if offset == 0 || copied != "two [literal]\nthree\nfour\nfive" {
					t.Fatalf("scrolling selection: offset=%d copied=%q rows=%q anchor=%d cursor=%d", offset, copied, view.copyText(), view.copyAnchor, view.copyCursor)
				}
			}
			view.Clear().AddItem("replacement", "", 0, nil)
			press(tcell.KeyRune, 'y', 0)
			if copied != "replacement" {
				t.Fatalf("copied stale selection: %q", copied)
			}
			view.Draw(screen)
			if view.copySelection {
				t.Fatal("changed contents must clear selection")
			}
		})
	}
}
