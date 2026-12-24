//go:build !linux

package mexec

import (
	"os"
	"os/exec"
)

func setSysProcAttr(cmd *exec.Cmd) {}

func signalChild(p *os.Process, sig os.Signal) error { return p.Signal(sig) }

func waitGroupExit(int, <-chan struct{}) {}

func groupAlive(int) bool { return false }
