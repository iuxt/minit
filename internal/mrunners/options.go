package mrunners

import (
	"context"
	"fmt"

	"github.com/yankeguo/minit/internal/mexec"
	"github.com/yankeguo/minit/internal/mlog"
	"github.com/yankeguo/minit/internal/munit"
)

type RunnerOptions struct {
	Unit       munit.Unit
	Exec       mexec.Manager
	Logger     mlog.ProcLogger
	OnCritical func(error) // notify before log draining or waiting for overlapping cron jobs
}

func (ro RunnerOptions) Print(message string) {
	ro.Logger.Print("minit: " + ro.Unit.Kind + "/" + ro.Unit.Name + ": " + message)
}

func (ro RunnerOptions) Printf(layout string, items ...any) {
	ro.Logger.Printf("minit: "+ro.Unit.Kind+"/"+ro.Unit.Name+": "+layout, items...)
}

func (ro RunnerOptions) Error(message string) {
	ro.Logger.Error("minit: " + ro.Unit.Kind + "/" + ro.Unit.Name + ": " + message)
}

func (ro RunnerOptions) Errorf(layout string, items ...any) {
	ro.Logger.Errorf("minit: "+ro.Unit.Kind+"/"+ro.Unit.Name+": "+layout, items...)
}

func (ro RunnerOptions) Execute(ctx context.Context) error {
	if ctx.Err() != nil {
		return nil
	}
	opts := ro.Unit.ExecuteOptions(ro.Logger)
	if ro.Unit.Critical && ro.OnCritical != nil {
		opts.OnFailure = func(err error) {
			if ctx.Err() == nil {
				ro.OnCritical(fmt.Errorf("%s: failed executing: %w", opts.Name, err))
				ro.Error("failed executing: " + err.Error())
			}
		}
	}
	err := ro.Exec.Execute(opts)
	// A command terminated by the supervisor during shutdown did not trigger
	// the shutdown. Keep the original signal or critical failure as the cause.
	if ctx.Err() != nil {
		return nil
	}
	return ro.PanicOnCritical("failed executing", err)
}

func (ro RunnerOptions) PanicOnCritical(message string, err error) error {
	if err == nil {
		return nil
	}

	ro.Error(message + ": " + err.Error())

	if ro.Unit.Critical {
		panic(fmt.Errorf("%s/%s: %s: %w", ro.Unit.Kind, ro.Unit.Name, message, err))
	} else {
		return nil
	}
}
