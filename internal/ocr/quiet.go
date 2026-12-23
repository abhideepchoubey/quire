//go:build !windows

package ocr

import "os/exec"

func quiet(c *exec.Cmd) *exec.Cmd { return c }
