//go:build unix

package jj

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestCommandCancellation(t *testing.T) {
	for _, force := range []bool{false, true} {
		t.Run(strconv.FormatBool(force), func(t *testing.T) {
			dir := t.TempDir()
			control := &CommandControl{}
			r := Runner{Root: dir, Control: control}
			ready := filepath.Join(dir, "ready")
			script := `sleep 60 & child=$!; printf '%s' "$child" > "$1"; wait`
			if force {
				script = `trap '' TERM; ` + script
			}
			done := make(chan Result, 1)
			go func() { done <- r.Custom("long command", false, []string{"sh", "-c", script, "test", ready}) }()
			deadline := time.Now().Add(5 * time.Second)
			var child int
			for time.Now().Before(deadline) {
				body, _ := os.ReadFile(ready)
				child, _ = strconv.Atoi(string(body))
				if child > 0 {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			defer control.Cancel(true)
			if child == 0 {
				t.Fatal("command did not start")
			}
			if err := control.Cancel(false); err != nil {
				t.Fatal(err)
			}
			if force {
				select {
				case result := <-done:
					t.Fatalf("interrupt-ignoring command exited early: %+v", result)
				case <-time.After(100 * time.Millisecond):
				}
				if err := control.Cancel(true); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case result := <-done:
				if !errors.Is(result.Err, ErrCancelled) || result.Outcome() != "cancelled" {
					t.Fatalf("result: %+v", result)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("cancellation did not stop process group")
			}
			deadline = time.Now().Add(3 * time.Second)
			for syscall.Kill(child, 0) == nil && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			if syscall.Kill(child, 0) == nil {
				t.Fatal("child process survived cancellation")
			}
			if result := r.Custom("followup", false, []string{"sh", "-c", "exit 0"}); !errors.Is(result.Err, ErrCancelled) {
				t.Fatal("cancelled action ran a followup")
			}
			control.Reset()
			if result := r.Custom("next action", false, []string{"sh", "-c", "exit 0"}); result.Err != nil {
				t.Fatal(result.Err)
			}
		})
	}
}
