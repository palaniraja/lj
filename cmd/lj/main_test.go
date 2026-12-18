package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestShellIntegration(t *testing.T) {
	for _, shell := range []string{"bash", "zsh"} {
		t.Run(shell, func(t *testing.T) {
			binary, err := exec.LookPath(shell)
			if err != nil {
				t.Skip(shell + " unavailable")
			}
			for _, mode := range []string{"switch", "cancel", "error"} {
				t.Run(mode, func(t *testing.T) {
					dir := t.TempDir()
					destination := filepath.Join(dir, "space ' quote $ directory\n")
					if err := os.Mkdir(destination, 0700); err != nil {
						t.Fatal(err)
					}
					stub := "#!/bin/sh\n[ \"$1\" = --cwd-file ] || exit 9\n[ \"$3\" = --repo ] || exit 10\n[ \"$4\" = 'argument with spaces' ] || exit 11\ncase \"$MODE\" in\nswitch) printf '%s\\0' \"$DESTINATION\" > \"$2\";;\nerror) printf '%s\\0' \"$DESTINATION\" > \"$2\"; exit 7;;\nesac\n"
					if err := os.WriteFile(filepath.Join(dir, "lj"), []byte(stub), 0700); err != nil {
						t.Fatal(err)
					}
					script := shellIntegration + "\nlj --repo 'argument with spaces'\nresult=$?\nif [ \"$MODE\" = error ]; then [ \"$result\" -eq 7 ] || exit 12; else [ \"$result\" -eq 0 ] || exit 13; fi\nprintf '%s' \"$PWD\"\n"
					cmd := exec.Command(binary, "-c", script)
					cmd.Dir = dir
					cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "DESTINATION="+destination, "MODE="+mode, "TMPDIR="+dir)
					out, err := cmd.CombinedOutput()
					if err != nil {
						t.Fatalf("shell wrapper: %v: %s", err, out)
					}
					want := dir
					if mode == "switch" {
						want = destination
					}
					resolved, err := filepath.EvalSymlinks(string(out))
					if err != nil {
						t.Fatal(err)
					}
					want, err = filepath.EvalSymlinks(want)
					if err != nil || resolved != want {
						t.Fatalf("directory = %q, want %q (%v)", out, want, err)
					}
					entries, err := os.ReadDir(dir)
					if err != nil {
						t.Fatal(err)
					}
					for _, entry := range entries {
						if strings.HasPrefix(entry.Name(), "lj-cwd.") {
							t.Fatal("shell wrapper leaked its handoff file")
						}
					}
				})
			}
		})
	}
}
