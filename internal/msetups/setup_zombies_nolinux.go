//go:build !linux

package msetups

import (
	"context"
	"sync"

	"github.com/yankeguo/minit/internal/mexec"
	"github.com/yankeguo/minit/internal/mlog"
)

func startZombieCleaner(context.Context, *sync.WaitGroup, mlog.ProcLogger, *mexec.ProcessManager) {}
