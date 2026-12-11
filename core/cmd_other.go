//go:build windows

package core

import (
	"os/exec"
	"time"
)

func configureBoundedCommand(cmd *exec.Cmd) {
	cmd.WaitDelay = time.Second
}
