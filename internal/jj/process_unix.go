//go:build unix

package jj

import (
	"errors"
	"os"
	"syscall"
)

func backgroundAttrs() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}

func (c *CommandControl) stopProcess() error {
	signal := syscall.SIGTERM
	if c.force {
		signal = syscall.SIGKILL
	}
	var err error
	if c.group {
		err = syscall.Kill(-c.process.Pid, signal)
	} else {
		err = c.process.Signal(signal)
	}
	if errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}
