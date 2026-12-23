package ocr

import (
	"os/exec"
	"syscall"
)

// quiet keeps a console window from flashing up.
func quiet(c *exec.Cmd) *exec.Cmd {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c
}
