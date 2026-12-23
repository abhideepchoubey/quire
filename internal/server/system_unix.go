//go:build !windows

package server

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// ours reports whether pid is a running copy of this program.
func ours(pid int) bool {
	c, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
	return err == nil && strings.HasPrefix(filepath.Base(strings.TrimSpace(string(c))), "quire")
}

func listPrinters() (out []printer, ok bool) {
	b, err := exec.Command("lpstat", "-e").Output()
	if err != nil {
		return nil, false
	}
	def, _ := exec.Command("lpstat", "-d").Output()
	for _, n := range strings.Fields(string(b)) {
		out = append(out, printer{n, strings.HasSuffix(strings.TrimSpace(string(def)), ": "+n)})
	}
	return out, true
}

func (s *Server) sendToPrinter(pdf []byte, title, name string, copies int, duplex bool) error {
	args := []string{"-n", strconv.Itoa(copies), "-t", title}
	if name != "" {
		args = append(args, "-d", name)
	}
	if duplex {
		args = append(args, "-o", "sides=two-sided-long-edge")
	}
	c := exec.Command("lp", append(args, "-")...)
	c.Stdin = bytes.NewReader(pdf)
	c.Env = append(os.Environ(), "LC_ALL=C")
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("printing failed: %s", strings.TrimSpace(string(out)))
	}
	return nil
}
