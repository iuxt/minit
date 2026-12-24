//go:build linux

package mexec

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOrphanReaperDoesNotStealExitStatus(t *testing.T) {
	manager := NewManager()
	for _, managed := range []bool{true, false} {
		cmd := exec.Command("/bin/true")
		if managed {
			done, err := manager.StartCommand(cmd)
			require.NoError(t, err)
			defer done()
		} else {
			require.NoError(t, cmd.Start())
			defer cmd.Process.Release()
		}
		pid := cmd.Process.Pid
		require.Eventually(t, func() bool {
			data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
			return err == nil && strings.Contains(string(data), ") Z ")
		}, time.Second, time.Millisecond)
		reaped, err := manager.ReapOrphan(pid)
		require.NoError(t, err)
		require.Equal(t, !managed, reaped)
		if managed {
			require.NoError(t, cmd.Wait())
		}
		reaped, err = manager.ReapOrphan(pid)
		require.NoError(t, err)
		require.False(t, reaped)
	}
}
