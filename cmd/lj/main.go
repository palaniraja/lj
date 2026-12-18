package main

import (
	"flag"
	"fmt"
	"os"

	"lj/internal/config"
	"lj/internal/jj"
	"lj/internal/ui"
)

var version = "dev"

const shellIntegration = `lj() {
    local cwd_file exit_code destination
    cwd_file=$(mktemp "${TMPDIR:-/tmp}/lj-cwd.XXXXXXXX") || return
    if command lj --cwd-file "$cwd_file" "$@"; then
        exit_code=0
    else
        exit_code=$?
    fi
    if [ "$exit_code" -eq 0 ] && IFS= read -r -d '' destination < "$cwd_file"; then
        builtin cd -- "$destination" || exit_code=$?
    fi
    command rm -f -- "$cwd_file"
    return "$exit_code"
}
`

func main() {
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "lj %s\nUsage: lj [options]\n", version)
		flag.PrintDefaults()
	}
	showVersion := flag.Bool("version", false, "Print the version and exit")
	repo := flag.String("repo", ".", "JJ workspace or a directory inside it")
	integration := flag.Bool("shell-integration", false, "Print the opt-in bash/zsh directory-switch function")
	cwdFile := flag.String("cwd-file", "", "Shell integration handoff file")
	flag.Parse()
	if *integration {
		fmt.Print(shellIntegration)
		return
	}
	if *showVersion {
		fmt.Println("lj", version)
		return
	}
	runner, err := jj.Open(*repo)
	if err != nil {
		fmt.Fprintln(os.Stderr, "lj:", err)
		os.Exit(1)
	}
	settings, warning := config.Load()
	runner.HistoryLimit = settings.HistoryLimit
	var destination string
	var leaveWorkspace func(string)
	if *cwdFile != "" {
		leaveWorkspace = func(path string) { destination = path }
	}
	if err = ui.Run(runner, settings, warning, version, leaveWorkspace); err == nil && destination != "" {
		err = os.WriteFile(*cwdFile, []byte(destination+"\x00"), 0600)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "lj:", runner.Redact(err.Error()))
		os.Exit(1)
	}
}
