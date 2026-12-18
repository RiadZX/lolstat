//go:build windows

package backup

import (
	"os/exec"
	"syscall"
)

// hideWindow stops git from flashing a console window when lolstat runs it.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
