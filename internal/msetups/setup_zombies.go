//go:build linux

package msetups

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/yankeguo/minit/internal/mexec"
	"github.com/yankeguo/minit/internal/mlog"
)

func startZombieCleaner(ctx context.Context, wg *sync.WaitGroup, log mlog.ProcLogger, manager *mexec.ProcessManager) {
	if os.Getpid() != 1 {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		runZombieCleaner(ctx, log, manager)
	}()
}

func runZombieCleaner(ctx context.Context, log mlog.ProcLogger, manager *mexec.ProcessManager) {
	chSig := make(chan os.Signal, 10)
	signal.Notify(chSig, syscall.SIGCHLD)
	defer signal.Stop(chSig)

	tk := time.NewTicker(time.Second * 30)
	defer tk.Stop()
	var chT <-chan time.Time

	for {
		select {
		case <-ctx.Done():
			return
		case <-chSig:
			if chT == nil {
				chT = time.After(time.Second * 3)
			}
		case <-tk.C:
			if chT == nil {
				chT = time.After(time.Second * 5)
			}
		case <-chT:
			chT = nil
			cleanZombieProcesses(log, manager)
		}
	}
}

func cleanZombieProcesses(log mlog.ProcLogger, manager *mexec.ProcessManager) {
	var (
		err  error
		pIDs []int
	)
	if pIDs, err = findZombieProcesses(); err != nil {
		log.Print("failed checking zombies:", err.Error())
		return
	}

	for _, pID := range pIDs {
		if reaped, err := manager.ReapOrphan(pID); err != nil {
			log.Errorf("wait for orphan %d: %v", pID, err)
		} else if reaped {
			log.Printf("zombie cleaned %d", pID)
		}
	}
}

func findZombieProcesses() (pIDs []int, err error) {
	var f *os.File
	if f, err = os.Open("/proc"); err != nil {
		return
	}
	defer f.Close()
	var dirnames []string
	if dirnames, err = f.Readdirnames(-1); err != nil {
		return
	}
	for _, dirname := range dirnames {
		if dirname[0] < '0' || dirname[0] > '9' {
			continue
		}
		var pID int
		if pID, err = strconv.Atoi(dirname); err != nil {
			return
		}
		var zombie bool
		if zombie, err = checkProcessIsZombie(pID); err != nil {
			err = nil
			continue
		}
		if zombie {
			pIDs = append(pIDs, pID)
		}
	}
	return
}

func checkProcessIsZombie(pID int) (zombie bool, err error) {
	var buf []byte
	if buf, err = os.ReadFile(fmt.Sprintf("/proc/%d/stat", pID)); err != nil {
		return
	}
	zombie = checkProcStatIsZombie(buf)
	return
}

func checkProcStatIsZombie(buf []byte) bool {
	if len(buf) == 0 {
		return false
	}
	idx := bytes.LastIndexByte(buf, ')')
	if idx < 0 {
		return false
	}
	buf = buf[idx+1:]
	buf = bytes.TrimSpace(buf)
	if len(buf) == 0 {
		return false
	}
	return buf[0] == 'Z'
}
