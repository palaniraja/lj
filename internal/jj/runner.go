package jj

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

const MinVersion = "0.47.0"

type Runner struct {
	Root         string
	HistoryLimit int
	binary       string
	patch        string
	Control      *CommandControl
}

var ErrCancelled = errors.New("command cancelled")

type CommandControl struct {
	mu        sync.Mutex
	process   *os.Process
	group     bool
	cancelled bool
	force     bool
}

func (c *CommandControl) Cancel(force bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cancelled = true
	c.force = c.force || force
	if c.process == nil {
		return nil
	}
	return c.stopProcess()
}

func (c *CommandControl) Cancelled() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cancelled
}

func (c *CommandControl) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cancelled, c.force = false, false
}

type Result struct {
	Args           []string
	Label          string
	Stdout, Stderr string
	Err            error
	Internal       bool
	Duration       time.Duration
}

func Open(dir string) (Runner, error) {
	binary, err := exec.LookPath("jj")
	if err != nil {
		return Runner{}, errors.New("jj is required on PATH (version " + MinVersion + " or newer)")
	}
	binary, err = filepath.Abs(binary)
	if err != nil {
		return Runner{}, err
	}
	r := Runner{Root: dir, binary: binary}
	v := r.JJ(true, false, "--version")
	if v.Err != nil {
		return Runner{}, fmt.Errorf("could not run jj --version: %w", v.Err)
	}
	if !supported(v.Stdout) {
		return Runner{}, fmt.Errorf("requires jj %s or newer; jj --version returned %q", MinVersion, strings.TrimSpace(v.Stdout))
	}
	root := r.Read("workspace", "root")
	if root.Err != nil {
		return Runner{}, errors.New("open lj from a JJ workspace or pass -repo")
	}
	r.Root = strings.TrimSuffix(root.Stdout, "\n")
	return r, nil
}

var version = regexp.MustCompile(`^jj (\d+)\.(\d+)\.(\d+)`)

func supported(s string) bool {
	parts := version.FindStringSubmatch(s)
	if len(parts) == 0 {
		return false
	}
	for i, min := range strings.Split(MinVersion, ".") {
		got, _ := strconv.Atoi(parts[i+1])
		want, _ := strconv.Atoi(min)
		if got != want {
			return got > want
		}
	}
	return true
}

func (r Runner) JJ(internal, terminal bool, args ...string) Result {
	if !terminal && len(args) > 0 && (args[0] == "absorb" || args[0] == "duplicate") {
		return r.runColor(internal, args)
	}
	flags := []string{"--no-pager"}
	if !terminal {
		flags = append(flags, "--color=never")
	}
	return r.run(r.binary, append(flags, args...), "", internal, terminal)
}

func (r Runner) runColor(internal bool, args []string) Result {
	return r.run(r.binary, append([]string{"--no-pager", "--color=always"}, args...), "", internal, false)
}

func (r Runner) Custom(label string, terminal bool, argv []string) Result {
	return r.run(argv[0], argv[1:], label, false, terminal)
}
func (r Runner) run(binary string, args []string, label string, internal, terminal bool) Result {
	cmd := exec.Command(binary, args...)
	cmd.Dir = r.Root
	out := Result{Args: cmd.Args, Label: label, Internal: internal}
	if label == "" {
		out.Args = append([]string{"jj"}, args...)
	}
	var stdout, stderr capped
	if terminal {
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	} else {
		if r.patch != "" {
			cmd.Stdin = strings.NewReader(r.patch)
		}
		cmd.SysProcAttr = backgroundAttrs()
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "SSH_ASKPASS_REQUIRE=never")
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
	}
	started := time.Now()
	cmd.WaitDelay = time.Second
	if r.Control == nil {
		out.Err = cmd.Run()
	} else {
		control := r.Control
		control.mu.Lock()
		if control.cancelled {
			control.mu.Unlock()
			out.Err = ErrCancelled
			return out
		}
		out.Err = cmd.Start()
		if out.Err == nil {
			control.process, control.group = cmd.Process, !terminal
		}
		control.mu.Unlock()
		if out.Err == nil {
			out.Err = cmd.Wait()
			control.mu.Lock()
			control.process = nil
			if control.cancelled {
				out.Err = ErrCancelled
			}
			control.mu.Unlock()
		}
	}
	out.Duration = time.Since(started)
	var exit *exec.ExitError
	if errors.As(out.Err, &exit) {
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() && status.Signal() == syscall.SIGINT {
			out.Err = ErrCancelled
		}
	}
	out.Stdout, out.Stderr = stdout.String(), stderr.String()
	return out
}

type capped struct {
	strings.Builder
	truncated bool
}

func (b *capped) Write(p []byte) (int, error) {
	n := len(p)
	if left := (2 << 20) - b.Len(); len(p) > left {
		p = p[:left]
		b.truncated = true
	}
	_, _ = b.Builder.Write(p)
	return n, nil
}
func (b *capped) String() string {
	if b.truncated {
		return b.Builder.String() + "\n[output truncated]"
	}
	return b.Builder.String()
}
func (r Result) StaleWorkspace() bool {
	return r.Err != nil && strings.Contains(r.Stderr, "jj workspace update-stale")
}

func (r Result) Outcome() string {
	if errors.Is(r.Err, ErrCancelled) {
		return "cancelled"
	}
	if r.Err == nil {
		return "ok"
	}
	var e *exec.ExitError
	if errors.As(r.Err, &e) && e.ExitCode() >= 0 {
		return fmt.Sprintf("exit %d", e.ExitCode())
	}
	return "failed or interrupted"
}

var escapes = regexp.MustCompile("\x1b(?:\\[[0-?]*[ -/]*[@-~]|\\][^\x07\x1b]*(?:\x07|\x1b\\\\))")
var urlAuth = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s]*@`)
var secret = regexp.MustCompile(`(?i)(token|password|secret|authorization|api[_-]?key)([=:][ \t]*)[^\s]+`)

func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, escapes.ReplaceAllString(s, ""))
}
func (r Runner) Redact(s string) string {
	if r.Root != "" && r.Root != "/" {
		s = strings.ReplaceAll(s, r.Root, "<repo>")
	}
	if home, _ := os.UserHomeDir(); home != "" && home != "/" {
		s = strings.ReplaceAll(s, home, "<home>")
	}
	return Clean(secret.ReplaceAllString(urlAuth.ReplaceAllString(s, "${1}<redacted>@"), "${1}${2}<redacted>"))
}
func Shell(args []string) string {
	quoted := make([]string, len(args))
	for i, s := range args {
		if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_./@:-=") == "" {
			quoted[i] = s
		} else {
			quoted[i] = "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
		}
	}
	return strings.Join(quoted, " ")
}
