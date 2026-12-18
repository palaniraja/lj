package jj

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

func backgroundAttrs() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
}

func (c *CommandControl) stopProcess() error {
	if c.group {
		if !c.force {
			return windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(c.process.Pid))
		}
		dir, err := windows.GetSystemDirectory()
		if err != nil {
			return err
		}
		return exec.Command(filepath.Join(dir, "taskkill.exe"), "/PID", strconv.Itoa(c.process.Pid), "/T", "/F").Run()
	}
	err := c.process.Kill()
	if errors.Is(err, os.ErrProcessDone) {
		return nil
	}
	return err
}
