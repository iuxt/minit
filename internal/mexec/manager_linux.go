//go:build linux

package mexec

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

func setSysProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func signalChild(p *os.Process, sig os.Signal) error {
	s, ok := sig.(syscall.Signal)
	if !ok {
		return syscall.EINVAL
	}
	err := syscall.Kill(-p.Pid, s)
	if err == syscall.ESRCH {
		return os.ErrProcessDone
	}
	return err
}

// ReapOrphan checks ownership under the same lock as StartCommand. A PID
// observed in /proc can already have disappeared or been reused.
func (m *ProcessManager) ReapOrphan(pid int) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if pid <= 0 || m.children[pid] != nil {
		return false, nil
	}
	for {
		n, err := syscall.Wait4(pid, nil, syscall.WNOHANG, nil)
		if err == syscall.EINTR {
			continue
		}
		if err == syscall.ECHILD {
			return false, nil
		}
		return n == pid, err
	}
}

func groupAlive(pid int) bool {
	err := syscall.Kill(-pid, 0)
	return err == nil || err == syscall.EPERM
}

// The leader has already been waited for. As PID 1 we can also collect
// adopted workers in this group, even after the regular reaper has stopped.
func waitGroupExit(pid int, forced <-chan struct{}) {
	for groupAlive(pid) {
		if os.Getpid() == 1 {
			if n, _ := syscall.Wait4(-pid, nil, syscall.WNOHANG, nil); n > 0 {
				continue
			}
		}
		select {
		case <-forced:
			return
		case <-time.After(25 * time.Millisecond):
		}
	}
}
